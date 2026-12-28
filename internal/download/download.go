// Package download keeps files of chats for the user: named, in the
// Downloads folder, or opened with the system's apps.
package download

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"mime"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/chomosuke9/wazzapclients/internal/model"
)

// Save writes data into the Downloads folder without overwriting.
func Save(name string, data []byte) (string, error) {
	f, err := Create(name)
	if err != nil {
		return "", err
	}
	_, err = f.Write(data)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return f.Name(), err
}

// SaveFile copies the file at path into the Downloads folder without
// overwriting.
func SaveFile(name, path string) (string, error) {
	src, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer src.Close()
	f, err := Create(name)
	if err != nil {
		return "", err
	}
	_, err = io.Copy(f, src)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return f.Name(), err
}

// Saved is what to tell the user once files of messages were saved, or ""
// for nothing: where, of how many, and what went wrong with the others.
func Saved(saved []string, of int, problem string) string {
	switch {
	case len(saved) == 1 && problem == "":
		return "Saved to " + saved[0]
	case len(saved) > 1 && problem == "":
		return fmt.Sprintf("Saved %d files to %s", len(saved), filepath.Dir(saved[0]))
	case len(saved) > 0:
		return fmt.Sprintf("Saved %d of %d files to %s. %s", len(saved), of, filepath.Dir(saved[0]), problem)
	}
	return problem
}

// Create creates a new file in the Downloads folder, numbering the
// name ("file (1).txt") rather than overwriting one.
func Create(name string) (*os.File, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	dir := filepath.Join(home, "Downloads")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	name = strings.Map(func(r rune) rune {
		if strings.ContainsRune(`<>:"/\|?*`, r) || r < 32 || isBidiFormatRune(r) {
			return '_'
		}
		return r
	}, name)
	ext := filepath.Ext(name)
	base := strings.TrimSuffix(name, ext)
	path := filepath.Join(dir, name)
	for i := 1; ; i++ {
		f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if errors.Is(err, os.ErrExist) && i < 1000 {
			path = filepath.Join(dir, base+" ("+strconv.Itoa(i)+")"+ext)
			continue
		}
		return f, err
	}
}

func isBidiFormatRune(r rune) bool {
	return r == 0x061C || r == 0x200E || r == 0x200F ||
		(r >= 0x202A && r <= 0x202E) ||
		(r >= 0x2066 && r <= 0x2069)
}

// Open opens a file with the system's default app for its type.
func Open(path string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", path)
	case "darwin":
		cmd = exec.Command("open", path)
	default:
		cmd = exec.Command("xdg-open", path)
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait() // reap the process
	return nil
}

// Name picks a name for m's file, saved: its own, or what it is and when it
// came.
func Name(m *model.Message) string {
	stamp := m.Time.Format("2006-01-02 at 15.04.05")
	switch m.Media {
	case model.MediaDocument:
		if m.FileName != "" {
			return m.FileName
		}
		return "WhatsApp Document " + stamp
	case model.MediaVideo, model.MediaGIF:
		return "WhatsApp Video " + stamp + ".mp4"
	case model.MediaVoice:
		return "WhatsApp Voice " + stamp + ".ogg"
	case model.MediaAudio:
		return "WhatsApp Audio " + stamp + Ext(m)
	case model.MediaSticker:
		return "WhatsApp Sticker " + stamp + ".webp"
	}
	return "WhatsApp Image " + stamp + ".jpg"
}

// Ext is the extension m's file gets, with its dot.
func Ext(m *model.Message) string {
	switch m.Media {
	case model.MediaVideo, model.MediaGIF:
		return ".mp4"
	case model.MediaVoice:
		return ".ogg"
	}
	if ext := strings.ToLower(filepath.Ext(m.FileName)); len(ext) > 1 && len(ext) <= 8 && safeExt(ext) {
		return ext
	}
	if t, _, err := mime.ParseMediaType(m.FileType); err == nil {
		switch t {
		case "audio/mpeg":
			return ".mp3"
		case "audio/ogg":
			return ".ogg"
		case "audio/mp4", "audio/aac":
			return ".m4a"
		case "application/pdf":
			return ".pdf"
		}
		if exts, _ := mime.ExtensionsByType(t); len(exts) > 0 {
			return exts[0]
		}
	}
	if m.Media == model.MediaAudio {
		return ".mp3"
	}
	return ".bin"
}

func safeExt(ext string) bool {
	for _, r := range ext[1:] {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9') {
			return false
		}
	}
	return true
}

// Export is a chat to export: its name, yours, its first message, and the
// times to export from and to, zero for all of it.
type Export struct {
	ChatID, Name, Me string
	First            string
	From, To         time.Time
}

// ExportChat writes a chat's messages as text, as WhatsApp's export does
// ("dd/mm/yyyy, HH:MM - Name: text", with media left out), to a file in the
// Downloads folder. page reads messages, as model.Backend's MessagesFrom.
// It returns what to tell the user.
func ExportChat(page func(chatID, id string, limit int) ([]*model.Message, error), x Export) (string, error) {
	const failed = "Couldn't export the chat."
	f, err := Create("WhatsApp Chat with " + x.Name + ".txt")
	if err != nil {
		return failed, err
	}
	path := f.Name()
	// Read the chat oldest first, a page at a time, writing each page
	// out before the next, so a long chat never sits in memory whole.
	w := bufio.NewWriter(f)
	const size = 500
	lines := 0
pages:
	for id := x.First; id != ""; {
		msgs, err := page(x.ChatID, id, size+1)
		if err != nil {
			// Half a chat isn't kept as if it were all of it.
			_ = f.Close()
			_ = os.Remove(path)
			return failed, err
		}
		id = ""
		if len(msgs) > size {
			id = msgs[size].ID
			msgs = msgs[:size]
		}
		for _, m := range msgs {
			if !x.From.IsZero() && m.Time.Before(x.From) {
				continue
			}
			if !x.To.IsZero() && m.Time.After(x.To) {
				break pages
			}
			lines++
			who := m.Sender
			switch {
			case m.FromMe:
				who = x.Me
			case who == "":
				who = x.Name
			}
			w.WriteString(m.Time.Format("02/01/2006, 15:04") + " - " + who + ": " + exportLine(m) + "\n")
		}
	}
	err = w.Flush()
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return failed, err
	}
	if lines == 0 {
		_ = os.Remove(path)
		return "There are no messages in that date range.", nil
	}
	return "Chat exported to " + path, nil
}

// exportLine is a message's line in an exported chat.
func exportLine(m *model.Message) string {
	if m.Kind == model.KindDeleted {
		return m.DeletedNote()
	}
	t := strings.Map(func(r rune) rune {
		switch r {
		case '⁨', '⁩', model.MentionNotifies, model.MentionAdmins, model.MentionGroup:
			return -1 // mention marks
		}
		return r
	}, m.Text)
	if m.Media != model.MediaNone {
		if t == "" {
			return "<Media omitted>"
		}
		return "<Media omitted>\n" + t
	}
	return t
}
