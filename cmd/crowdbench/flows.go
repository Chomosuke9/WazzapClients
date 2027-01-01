package main

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/polymorfa/hypermeow/proto/waE2E"
	"github.com/polymorfa/hypermeow/types"
	"google.golang.org/protobuf/proto"

	"github.com/chomosuke9/wazzapclients/internal/bot"
)

//go:embed flows/*.flow.json
var flowFiles embed.FS

// flows reads the flows the app runs, which look at every message.
func flows() ([]bot.Made, error) {
	names, err := fs.Glob(flowFiles, "flows/*")
	if err != nil {
		return nil, err
	}
	var made []bot.Made
	for _, n := range names {
		data, err := flowFiles.ReadFile(n)
		if err != nil {
			return nil, err
		}
		read, skipped, err := bot.ReadFlows(data)
		if err != nil || len(read) != 1 || len(skipped) > 0 {
			return nil, fmt.Errorf("%s: %v %v", n, err, skipped)
		}
		x := bot.Bot{Name: read[0].Name, Flow: read[0].Flow, On: true}
		if err := x.Check(); err != nil {
			return nil, fmt.Errorf("%s: %w", n, err)
		}
		made = append(made, bot.Made{Bot: x})
	}
	return made, nil
}

// addFlows gives the app its flows, as the Bot builder of another computer
// does.
func (a *app) addFlows(ctx context.Context) error {
	made, err := flows()
	if err != nil {
		return err
	}
	var paths [][]string
	var bad error
	if err := a.call(ctx, "BotSave", []any{made}, &paths, &bad); err != nil {
		return err
	}
	if bad != nil {
		return bad
	}
	return a.call(ctx, "BotsOn", []any{true})
}

func words(m *waE2E.Message) string {
	return m.GetConversation() + m.GetExtendedTextMessage().GetText()
}

// isMenu tells whether m is the list of flows/menu.flow.json, its words and
// all its rows, as a list message or as a button that opens one.
func isMenu(m *waE2E.Message) bool {
	l, i := m.GetListMessage(), m.GetInteractiveMessage()
	var rows []string
	for _, s := range l.GetSections() {
		for _, r := range s.GetRows() {
			rows = append(rows, r.GetTitle())
		}
	}
	for _, b := range i.GetNativeFlowMessage().GetButtons() {
		var p struct {
			Sections []struct {
				Rows []struct {
					Title string `json:"title"`
				} `json:"rows"`
			} `json:"sections"`
		}
		if b.GetName() != "single_select" || json.Unmarshal([]byte(b.GetButtonParamsJSON()), &p) != nil {
			continue
		}
		for _, s := range p.Sections {
			for _, r := range s.Rows {
				rows = append(rows, r.Title)
			}
		}
	}
	return strings.HasSuffix(l.GetDescription()+i.GetBody().GetText(), "! What would you like today?") &&
		slices.Equal(rows, []string{"Nasi goreng", "Mie ayam", "Sate ayam", "Es teh", "Kopi susu"})
}

var thanks = regexp.MustCompile(`^, and thank you for order number \d+! 🎉$`)

// isPrice tells whether s is what flows/order.flow.json answers to n: the
// price its code worked out, with thanks from the fourth order on.
func isPrice(s string, n int) bool {
	price := 15 * n * 1000
	if n >= 10 {
		price = price * 9 / 10
	}
	rest, ok := strings.CutPrefix(s, fmt.Sprintf("%d for Rp %d.%03d", n, price/1000, price%1000))
	return ok && (rest == "." || thanks.MatchString(rest))
}

// askFlows has someone in the group use the flows, one after another:
// a list, a question with its answer and some code, and a photo made into a
// sticker. It returns how long each answer took; lost counts those that
// never came.
func (c *crowd) askFlows(group types.JID, times int) (took []time.Duration, lost int, err error) {
	p := c.people[0]
	text := func(s string) *waE2E.Message { return &waE2E.Message{Conversation: proto.String(s)} }
	photo := proto.Clone(c.media.photos[0]).(*waE2E.ImageMessage)
	photo.Caption = proto.String(".s")
	for i := range times {
		for _, q := range []struct {
			ask    *waE2E.Message
			answer func(*waE2E.Message) bool
		}{
			{text(".menu"), isMenu},
			{text(".order"), func(m *waE2E.Message) bool { return words(m) == "How many?" }},
			{text(fmt.Sprint(1 + i%12)), func(m *waE2E.Message) bool { return isPrice(words(m), 1+i%12) }},
			{&waE2E.Message{ImageMessage: photo}, func(m *waE2E.Message) bool { return m.GetStickerMessage() != nil }},
		} {
			at := time.Now()
			if _, err := p.cli.SendMessage(c.ctx, group, q.ask); err != nil {
				return nil, 0, fmt.Errorf("asking a flow: %w", err)
			}
			for late, done := time.After(15*time.Second), false; !done; {
				select {
				case m := <-c.answers: // other messages too, such as a group key's
					if done = q.answer(m); done {
						took = append(took, time.Since(at))
					}
				case <-late:
					lost++
					done = true
				case <-c.ctx.Done():
					return nil, 0, c.ctx.Err()
				}
			}
		}
	}
	if len(took) == 0 {
		return nil, lost, errors.New("no flow answered")
	}
	return took, lost, nil
}
