package ui

import "strings"

// Settings > Chats > Replace text with emoji, as WhatsApp has: a text face
// typed with a space after it, like ":)", becomes its emoji.

// prefEmojiReplace turns it off when "off".
const prefEmojiReplace = "emoji_replace"

// emoticons are the text faces replaced, and their emoji.
var emoticons = map[string]string{
	":)": "🙂", ":-)": "🙂", ":(": "🙁", ":-(": "🙁", ":D": "😀", ":-D": "😀",
	";)": "😉", ";-)": "😉", ":P": "😛", ":-P": "😛", ":p": "😛", ":O": "😮", ":o": "😮",
	":*": "😘", "<3": "❤️", "</3": "💔", ":'(": "😢", ":|": "😐", "B)": "😎", "xD": "😆", "XD": "😆",
	":/": "😕", "-_-": "😑", "^_^": "😊", "O:)": "😇", ">:(": "😠",
}

// replaceEmoticon swaps the text face just before a space that was just
// typed in the composer for its emoji.
func (u *UI) replaceEmoticon(before string) {
	if !prefOn(u.backend, prefEmojiReplace) {
		return
	}
	ed := &u.conv.composer
	txt, old := []rune(ed.Text()), []rune(before)
	if len(txt) != len(old)+1 {
		return
	}
	at := 0
	for at < len(old) && txt[at] == old[at] {
		at++
	}
	if txt[at] != ' ' && txt[at] != '\n' {
		return
	}
	// The word before the space, which starts the text or follows a space.
	i := at
	for i > 0 && txt[i-1] != ' ' && txt[i-1] != '\n' && at-i < 4 {
		i--
	}
	if i > 0 && txt[i-1] != ' ' && txt[i-1] != '\n' {
		return
	}
	word := string(txt[i:at])
	ch, ok := emoticons[word]
	if !ok || strings.Contains(word, "http") {
		return
	}
	ed.SetCaret(i, at)
	ed.Insert(ch)
	ed.SetCaret(i+len([]rune(ch))+1, i+len([]rune(ch))+1)
	u.rememberEmoji(ch)
}
