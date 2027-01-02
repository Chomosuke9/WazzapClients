// Package model holds the data types shared by the UI and its backends
// (the real WhatsApp connection in internal/wa, or demo data in internal/mock).
package model

import (
	"crypto/rand"
	"encoding/hex"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// Receipt is the delivery state of an outgoing message.
type Receipt int

const (
	Pending Receipt = iota
	Sent
	Delivered
	Read
)

// Failed is an outgoing message that couldn't be sent. It comes before
// Pending, so receipts that only move forward still lift it if the message
// turns out to have gone out after all.
const Failed Receipt = -1

// Kind is how a message is drawn.
type Kind int

const (
	KindText    Kind = iota
	KindImage        // photo or video: thumbnail/picture above an optional caption
	KindDeleted      // "This message was deleted"
	KindSticker      // borderless picture
	// KindUnsupported is a message of a type the app can't show.
	KindUnsupported
	// KindViewOnce is a view once photo, video or voice message: a pill
	// that opens it (see Message.Opened and Message.OnPhone).
	KindViewOnce
	// KindSystem is a note about the chat rather than a message: "Alice
	// added Bob", "Bob changed the group name", a missed call. It is drawn
	// as a grey chip in the middle (Text, with Notice saying how).
	KindSystem
	// KindWaiting is a message that came but couldn't be decrypted yet:
	// "Waiting for this message", until its sender's phone sends it again
	// and the message takes its place. One that came while the chat's
	// Restricted chat was on has Restricted set.
	KindWaiting
)

// Notice is what a system message (KindSystem) is about, for the ones the
// chat draws differently from a plain note.
type Notice int

const (
	NoticePlain Notice = iota
	// NoticeMissedCall shows a red phone and the call's time.
	NoticeMissedCall
	// NoticeSecurity is a contact's security code changing; clicking it
	// shows the code.
	NoticeSecurity
	// NoticeTimer is disappearing messages turned on or off.
	NoticeTimer
	// NoticeReactions is a group's default reactions changed; its "View
	// reactions" opens them.
	NoticeReactions
	// NoticeRestricted is Restricted chat turned on or off; its "Learn
	// more" opens the chat's Restricted chat page.
	NoticeRestricted
)

// ButtonKind is what a message button does.
type ButtonKind int

const (
	ButtonReply ButtonKind = iota // sends a quick reply
	ButtonURL                     // opens a link
	ButtonCopy                    // copies a code
	ButtonList                    // opens a list to pick a reply from
	ButtonCall                    // calls a number (Value is a tel: link)
	ButtonPhone                   // only a phone runs it (Value is its native flow's name)
)

// Offer is a limited time offer: clicking its card copies its code, or
// opens its link when it has none.
type Offer struct {
	Header    string // the message's header, which goes over the card; Text starts with it
	Text      string // its title
	Code, URL string
	Ends      time.Time // zero for no end
}

// ChannelOrigin names the channel post a message was forwarded from.
type ChannelOrigin struct {
	ID       string // the channel's JID
	Name     string // as the forward named it
	ServerID int    // the post's server ID in the channel
}

// Button is one of the buttons under a business or bot message.
type Button struct {
	Kind  ButtonKind
	Label string
	// Value is the reply's ID, the link or the code to copy.
	Value string
	// Sections are a list button's choices.
	Sections []ListSection
}

// ListSection is a titled group of a list button's choices.
type ListSection struct {
	Title string
	Rows  []ListRow
}

// ListRow is one choice of a list button; picking it answers with its ID.
type ListRow struct {
	ID, Title, Description string
}

// Media identifies attachment types, for preview icons and labels.
type Media int

const (
	MediaNone Media = iota
	MediaImage
	MediaVideo
	MediaGIF
	MediaVoice
	MediaAudio
	MediaDocument
	MediaSticker
	MediaLocation
	MediaContact
	MediaPoll
	// MediaEventInvite is one of WhatsApp's events: a gathering or call
	// with a date that people say whether they'll go to (Message.Event).
	MediaEventInvite
	// MediaStickerPack is a sticker pack someone shared (Message.Pack):
	// its picture is the pack's thumbnail.
	MediaStickerPack
)

// Quote is the message a reply points to.
type Quote struct {
	ID       string // quoted message ID, to jump to it
	Sender   string
	SenderID string
	Text     string
	Media    Media
	Round    bool // it quotes a video note (see Message.Round)
	// Status marks a reply to a status update, whose ID is ID: it's in no
	// chat.
	Status bool
	// Album marks a reply to a whole album: ID is the album's
	// (Message.Album), which no message has for its own.
	Album bool
	// ViewOnce marks a quote of a view once message or a Zap: Text is
	// empty, since what it shows is shown once.
	ViewOnce bool
}

// AlbumSize is how many pictures an album has.
type AlbumSize struct{ Photos, Videos int }

// Text words an album, as a reply to it shows it ("Album" when its size
// isn't known), and tells what it's of, for its icon.
func (a AlbumSize) Text() (string, Media) {
	count := func(n int, one, more string) string {
		if n == 1 {
			return "1 " + one
		}
		return strconv.Itoa(n) + " " + more
	}
	switch {
	case a.Photos > 0 && a.Videos > 0:
		return count(a.Photos, "photo", "photos") + ", " + count(a.Videos, "video", "videos"), MediaImage
	case a.Videos > 0:
		return count(a.Videos, "video", "videos"), MediaVideo
	case a.Photos > 0:
		return count(a.Photos, "photo", "photos"), MediaImage
	}
	return "Album", MediaImage
}

// Reply is a reply to an announcement of a community, by a member who
// needn't be an admin.
type Reply struct {
	ID               string
	SenderID, Sender string // "You" when Me
	Me               bool
	Text             string
	Time             time.Time
	Receipt          Receipt // of yours: Pending, Sent or Failed
	// Revoked is when it was deleted, for one kept with PrefKeepDeleted;
	// DeletedBy and DeletedByMe are as in Message.
	Revoked     time.Time
	DeletedBy   string
	DeletedByMe bool
}

// PinForever is PinMessage's duration for a pin that never ends
// (WhatsApp's "Always").
const PinForever time.Duration = -1

// PinsMax is how many messages a chat keeps pinned: a further pin takes
// the oldest one's place.
const PinsMax = 4

// Message is a single conversation entry.
type Message struct {
	ID     string
	ChatID string
	Kind   Kind
	Media  Media
	// Round marks a video note (a ptvMessage): a MediaVideo that plays in a
	// circle in the chat instead of a bubble.
	Round bool
	// Lottie marks a Lottie sticker (application/was): its media is a zip
	// of animations, and a premium one's second animation is an effect
	// played around it.
	Lottie bool
	// Sound marks a sticker with a sound (an audioStickerMessage), which
	// plays when it's asked to: Backend.StickerSound has its file.
	Sound    bool
	Duration int // seconds, for voice messages
	FromMe   bool
	Sender   string // display name; group chats only
	// SenderPhone is the sender's phone number, formatted, when Sender is
	// their push name ("~Name", someone you haven't saved): WhatsApp
	// shows it at the other end of the name's line. Group chats only.
	SenderPhone string
	SenderID    string // sender JID; group chats only
	// SenderLabel is the tag the sender gave themselves in the group
	// ("Tyrant"), shown beside their name; "" for none.
	SenderLabel string
	Text        string
	Time        time.Time
	Receipt     Receipt
	Quote       *Quote
	// Reactions counts the reactions to the message by emoji, the most
	// given first, and MyReaction is yours ("" for none).
	Reactions  []ReactionCount
	MyReaction string
	// Stickers are the stickers people reacted to the message with, each
	// person's latest, oldest first.
	Stickers []StickerReaction
	// Starred and Pinned mirror the message menu's Star and Pin.
	Starred, Pinned bool
	// Disappears is set on a message sent with a disappearing messages
	// timer, and Kept on one someone kept in the chat (Keep in chat).
	Disappears, Kept bool
	Forwarded        bool
	// ForwardedMany marks a message forwarded five times or more
	// ("Forwarded many times").
	ForwardedMany bool
	// FromChannel is the channel a message forwarded from one came from
	// (its ContextInfo's forwardedNewsletterMessageInfo): its name heads
	// the bubble under "Forwarded", and a View channel button opens it.
	FromChannel *ChannelOrigin
	// Footer is the small print under a business message's text, and
	// Buttons its buttons.
	Footer  string
	Buttons []Button
	// Thumb is a small JPEG preview for image and video messages, and a
	// link preview's picture.
	Thumb []byte
	// HD marks a picture or video that was sent in HD, which is the file
	// that downloads.
	HD bool
	// HDOffered marks a picture someone sent in HD that shows in standard
	// quality, as Settings > Chats > Auto-download quality chose: WantHD
	// fetches the HD file.
	HDOffered bool
	// FileName, FileSize (bytes), FileType (MIME type) and Pages describe a
	// document or audio file; FileSize a picture or video too. A document's Text is its caption, or its file
	// name when it has none.
	FileName string
	FileSize int64
	FileType string
	Pages    int
	// Waveform is a voice message's loudness over time: up to 64 samples
	// from 0 to 100.
	Waveform []byte
	// ImageA and ImageB are gradient colors used by demo data instead of Thumb.
	ImageA, ImageB uint32
	// Album is the ID of the album a photo or video was sent in, with
	// others, or "". The chat shows an album's pictures as one grid.
	Album string
	// Whole makes a picture given as the message to reply to stand for its
	// whole album, Album. No stored message has it.
	Whole *AlbumSize
	// Edited is when the text (or caption) was last edited; zero when it
	// never was.
	Edited time.Time
	// Revoked is when it was deleted for everyone, for a message kept
	// with PrefKeepDeleted; zero otherwise.
	Revoked time.Time
	// DeletedBy is the group admin who deleted it for everyone (KindDeleted
	// or Revoked), when that wasn't its sender, and DeletedByMe is set
	// when that admin was you.
	DeletedBy   string
	DeletedByMe bool
	// Link is the preview of a link in Text, or nil. Its picture is Thumb.
	Link *LinkPreview
	// Location is where a location message points (its map is Thumb),
	// Contacts the cards a contact message shares, Poll a poll with its
	// votes and Event an event with its answers; each nil (or empty)
	// otherwise. A poll's question and an event's name are also Text.
	Location *Location
	Contacts []ContactCard
	Poll     *PollState
	Event    *EventInfo
	// Pack is the sticker pack a MediaStickerPack message shares, or the
	// one of WhatsApp's own a link in the text points to
	// (wa.me/stickerpack/<id>): both have a "View sticker pack" button.
	Pack *StickerPack
	// Replies counts the replies to an announcement of a community, which
	// show under it instead of in the chat (Backend.Replies).
	Replies int
	// Views and Forwards are how many people saw a channel's post and
	// forwarded it, as the server counts them; 0 when it hasn't said.
	Views, Forwards int
	// Opened is set on a view once message (KindViewOnce) once it was
	// opened on this computer, and OnPhone while its media never came to
	// it: WhatsApp sends view once media only to the phone, so it shows
	// once someone replies to it, which carries it along.
	Opened, OnPhone bool
	// Offer is a business message's offer, a card between its header and
	// its text.
	Offer *Offer
	// Payment is a payment message's card, over its text: an order's, or a
	// Pix key's.
	Payment *Payment
	// Cards are a carousel's, side by side under the message: each a
	// message of its own, with its picture, text and buttons, whose ID is
	// CardID's.
	Cards []*Message
	// Zap is set on a Zap (WhatsApp's Instants): a photo or video from the
	// camera that opens once, like a view once message (KindViewOnce), but
	// comes to linked devices too and can't be opened after ZapLifetime.
	// Its sender can open their own as often as they like.
	Zap bool
	// Restricted is set on a message waiting (KindWaiting) because it came
	// while the chat's Restricted chat was on: phones leave linked devices
	// out then, and your phone sends it once Restricted chat is off.
	Restricted bool
	// LocationRequest is a request for the recipient's location
	// (requestLocationMessage), which only the phone can answer, and
	// RequestCanceled is set once its sender took it back.
	LocationRequest, RequestCanceled bool
	// Whisper is the display names of the members a /whisper went to. It is
	// set only on the local-only record a whisper leaves in the chat (see
	// Backend.SendWhisper): the message is drawn as yours but marked as seen
	// by those members alone. Empty on every ordinary message.
	Whisper []string
	// Notice is what a system message (KindSystem) is about.
	Notice Notice
	// Moved is set on a system message about members who joined or left.
	Moved *MembersMoved
	// StatusMention is set on a message saying its sender mentioned you,
	// or the group it came to, in a status update: a card in its bubble
	// (Text is empty). Nil on every other message.
	StatusMention *StatusMention
	// Rich is an AI's answer in sections (rich.go), drawn instead of Text,
	// which holds it as plain text. Nil on every other message.
	Rich *RichResponse
	// Call is set on a voice or video call (call.go): a card in its bubble,
	// the caller's (Text is empty). Nil on every other message.
	Call *Call
}

// MembersMoved are the people a system message says joined a group, or left
// it (or were removed), besides you.
type MembersMoved struct {
	Left       bool
	IDs, Names []string // in the same order
}

// StatusMention is the status update a message says mentioned you or a
// group of yours, privately: only those mentioned learn of it.
type StatusMention struct {
	StatusID string
	// Group is set when the group was mentioned; otherwise you were.
	Group bool
	// Found is set while the status is kept (a day after it was posted):
	// Media, Text and Background are what it shows and Thumb its picture.
	Found      bool
	Media      Media
	Text       string
	Thumb      []byte
	Background uint32
}

// StickerPack is a pack of stickers: one a sticker app made (shared in a
// chat as a zip of its stickers), or one of WhatsApp's own, from its
// sticker store.
type StickerPack struct {
	// ID is the pack's: WhatsApp's own are named ("Flump"), a sticker
	// app's are its content provider and a UUID.
	ID                     string
	Name, Publisher, About string
	Count                  int   // stickers in it, 0 when unknown
	Size                   int64 // bytes, 0 when unknown
	// FirstParty marks one of WhatsApp's own, which a wa.me/stickerpack
	// link points to.
	FirstParty bool
	// Lottie and Animated say what its stickers are.
	Lottie, Animated bool
	// Added marks a pack added to the sticker picker, which shows it as a
	// tab of its own.
	Added bool
}

// Location is a place or position someone shared.
type Location struct {
	Lat, Lng      float64
	Name, Address string
	URL           string // the place's web page, or ""
	// Live is a live location, which moves while it is shared.
	Live bool
}

// MapURL is a link that shows the location on a map.
func (l *Location) MapURL() string {
	return "https://maps.google.com/maps?q=" + strconv.FormatFloat(l.Lat, 'f', -1, 64) + "," +
		strconv.FormatFloat(l.Lng, 'f', -1, 64)
}

// ContactCard is one contact a contact message shares.
type ContactCard struct {
	Name   string
	Phones []ContactPhone
}

// ContactPhone is a phone number on a contact card.
type ContactPhone struct {
	Number string // as the card writes it
	// WAID is the number's digits when the card says it is on WhatsApp.
	WAID string
}

// WhatsApp returns the first number of the card that is on WhatsApp, or
// "".
func (c *ContactCard) WhatsApp() string {
	for _, p := range c.Phones {
		if p.WAID != "" {
			return p.WAID
		}
	}
	return ""
}

// PollState is a poll's options and the votes for each so far.
type PollState struct {
	Options []PollOption
	// Max is how many options a voter may pick; 0 means any number.
	Max int
	// Voters counts the people who voted for at least one option.
	Voters int
	// End is when voting closes; zero means never.
	End time.Time
	// HideVoters hides who voted for what: everyone sees only the counts.
	HideVoters bool
	// Quiz is a quiz: one answer is right (Correct, an index into
	// Options, or -1 when it's unknown), shown once you answered, and an
	// answer is final.
	Quiz    bool
	Correct int
	// AllowAdd lets anyone add options, not only its sender.
	AllowAdd bool
}

// PollMaxOptions is how many options WhatsApp lets a poll have.
const PollMaxOptions = 12

// Ended reports whether voting has closed at now.
func (p *PollState) Ended(now time.Time) bool { return !p.End.IsZero() && !now.Before(p.End) }

// Answered reports whether you voted.
func (p *PollState) Answered() bool {
	for _, o := range p.Options {
		if o.Mine {
			return true
		}
	}
	return false
}

// Multiple reports whether a voter may pick more than one option.
func (p *PollState) Multiple() bool { return p.Max != 1 }

// PollOption is one answer of a poll.
type PollOption struct {
	Name  string
	Votes int
	Mine  bool // you voted for it
	// Faces are the IDs of up to three people who voted for it, newest
	// first, for their pictures.
	Faces []string
	// AddedBy is who added it after the poll was sent, or "".
	AddedBy string
}

// EventInfo is an event: a gathering or call, with whether people will
// come.
type EventInfo struct {
	Name, Description string
	// Start is when it begins; End is zero when it has no set end.
	Start, End time.Time
	Place      *Location // where it is, or nil
	// JoinLink is the call link of an online event, or "".
	JoinLink string
	Canceled bool
	// Going, Maybe and NotGoing count the answers, and Mine is yours.
	Going, Maybe, NotGoing int
	Mine                   RSVP
}

// RSVP is an answer to an event.
type RSVP int

const (
	RSVPNone RSVP = iota
	RSVPGoing
	RSVPNotGoing
	RSVPMaybe
)

// ReactionCount is how many people reacted to a message with one emoji.
type ReactionCount struct {
	Emoji string
	Count int
}

// ReactionTotal is how many people reacted to m.
func (m *Message) ReactionTotal() int {
	n := 0
	for _, r := range m.Reactions {
		n += r.Count
	}
	return n
}

// StickerReaction is a sticker someone reacted to a message with: a
// sticker message of its own on the wire, which points to the message and
// shows on its bubble's corner instead of in the chat.
type StickerReaction struct {
	// ID is the sticker message's own: Backend.MediaData has its file
	// under the chat and this ID, and deleting it takes the reaction back.
	ID string
	// SenderID is who reacted (their JID, yours when Me) and Sender their
	// name ("You" when Me).
	SenderID, Sender string
	Me               bool
	Lottie           bool // a Lottie sticker (see Message.Lottie)
	Sound            bool // a sticker with a sound (see Message.Sound)
	Time             time.Time
}

// StickerSound is the sound of a sticker to send.
type StickerSound struct {
	Ogg      []byte // Opus in OGG
	Seconds  int
	Waveform []byte // 64 loudness values, 0 to 100
}

// Message is the reaction's sticker as a sticker message of the chat
// chatID, for what draws and plays stickers.
func (r StickerReaction) Message(chatID string) *Message {
	return &Message{ID: r.ID, ChatID: chatID, Kind: KindSticker, Media: MediaSticker, Lottie: r.Lottie, Sound: r.Sound,
		FromMe: r.Me, SenderID: r.SenderID, Sender: r.Sender, Time: r.Time}
}

// StickerReactsMax is how many sticker reactions to a message each
// person keeps, as on WhatsApp: the newest.
const StickerReactsMax = 20

// Reactor is one person's reaction to a message. ID is their JID (yours
// when Me), and Name "You" when Me.
type Reactor struct {
	ID, Name string
	Me       bool
	Emoji    string
	Time     time.Time
}

// Vote is one person's vote in a poll, or answer to an event.
type Vote struct {
	ID, Name string
	Me       bool
	Time     time.Time
	// Options are the poll options they picked (indexes into
	// PollState.Options), or RSVP their answer to the event.
	Options []int
	RSVP    RSVP
}

// LinkPreview is the card a text message shows for a link in it: what the
// sender's app read from the page.
type LinkPreview struct {
	URL         string // the link as it appears in the text
	Title       string
	Description string
	// W and H are the size of its big picture, which the wide card shows
	// above the title (Backend.MediaData has it); 0 without one.
	W, H int
}

// Shown reports whether a message with text should show the preview: an
// edit can take the link out.
func (l *LinkPreview) Shown(text string) bool {
	return l != nil && (l.Title != "" || l.Description != "") &&
		(l.URL == "" || strings.Contains(text, l.URL))
}

// EditWindow is how long after sending a message you can edit it, as in
// WhatsApp.
const EditWindow = 15 * time.Minute

// DeletedNote is what a message deleted for everyone shows in its place,
// telling a group admin's delete from its sender's.
func (m *Message) DeletedNote() string {
	switch {
	case m.DeletedByMe:
		return "You deleted this message as admin"
	case m.DeletedBy != "":
		return "This message was deleted by admin " + m.DeletedBy
	case m.FromMe:
		return "You deleted this message"
	}
	return "This message was deleted"
}

// CanEdit reports whether you can still edit m at now: one of your own
// sent text messages, photos or videos.
func (m *Message) CanEdit(now time.Time) bool {
	if !m.FromMe || m.Kind == KindDeleted || !m.Revoked.IsZero() || m.Kind == KindUnsupported || m.Kind == KindWaiting || m.Forwarded ||
		m.Receipt == Pending || m.Receipt == Failed || now.Sub(m.Time) > EditWindow {
		return false
	}
	switch m.Media {
	case MediaNone:
		return m.Text != ""
	case MediaImage, MediaVideo, MediaGIF:
		return !m.Round // a video note has no caption
	}
	return false
}

// Version is one earlier text of an edited message.
type Version struct {
	Text string    // as Message.Text shows it
	Time time.Time // when it was sent or edited to this
}

// Transcript is what a voice message was transcribed to.
type Transcript struct {
	Lang  string // the language asked for (internal/transcribe's code, or its Auto)
	Model string // the model that heard it
	Text  string // "" when no words were heard
}

// Translation is what a message's text was translated to on this computer.
type Translation struct {
	From, To string // the languages (internal/translate's codes)
	// Of is a hash of the text translated: an edit makes it stale.
	Of string
	// Text is the translation, with the message's formatting and
	// mentions; "" when it was found to be in another language already.
	Text string
}

// MentionRef is an @mention in text to edit: the text shows "@" + Name,
// and ID is who it notifies (a JID, or "@all", "@admin" or "@custom").
type MentionRef struct {
	Name, ID string
	// People are whom a "@custom" or "@admin" mention notifies.
	People []string
	// Unsure means the message doesn't say whose People are (it has more
	// than one group mention and no MentionSeparator): they're everyone it
	// notifies that its text doesn't name.
	Unsure bool
}

// Chat is a one-to-one or group conversation. Messages are not part of it:
// the UI loads them from the Backend when the chat is opened.
type Chat struct {
	ID   string
	Name string
	// Notice is a security code change newer than Last: WhatsApp shows it
	// as the chat's preview without making it the chat's activity, so it
	// doesn't move the chat up.
	Notice  *Message
	IsGroup bool
	Pinned  bool
	// PinnedAt is when the chat was pinned: pinned chats keep the order
	// they were pinned in, the latest first, whatever arrives.
	PinnedAt time.Time
	Muted    bool
	// MuteUntil is when a timed mute ends; zero while muted means always.
	MuteUntil time.Time
	// MuteAll is WhatsApp's "Mute @all mentions": an @all in a muted
	// group doesn't notify you.
	MuteAll  bool
	Archived bool
	// Locked is a chat locked on the phone (Chat lock): it shows only in
	// Locked chats, which open with the secret code, and is left out of
	// the list, its search and the notifications' text.
	Locked bool
	// Reactions are a group's own default reactions (the reaction bar's
	// six), set by a member with WhatsApp Plus; empty means WhatsApp's.
	Reactions []string
	Favorite  bool
	Self      bool // the "message yourself" chat
	// Bot is an AI's chat (Meta AI): named by the bot's profile, shown
	// with a verified badge, its streamed answers never marked edited.
	Bot bool
	// General is a community's General chat, which shows a speech bubble
	// while it has no picture.
	General bool
	// Left marks a group you're no longer a member of (you left or were
	// removed): it can't be sent to, only deleted.
	Left bool
	// Unread counts unread messages; -1 means marked as unread.
	Unread int
	// Mentioned means one of the unread messages of a group mentions you
	// (or everyone) or replies to you. It only counts while Unread > 0.
	Mentioned bool
	// Disappearing is the disappearing-messages timer in seconds (0 =
	// off); the chat list marks the avatar while it is on.
	Disappearing uint32
	Time         time.Time // last activity, used for ordering
	Last         *Message
	Typing       []Typist // who is typing, first to start first; empty when nobody is
	Presence     string   // header subtitle, e.g. "online"
	// LastSeen is when a person who isn't online was, when they show it;
	// the header says so while Presence is empty.
	LastSeen time.Time
}

// Typist is someone typing in a chat.
type Typist struct {
	Name string
	ID   string // in groups, their ID
}

// SetTyping adds who to the chat's typists, or takes them off. Stopping
// with no name or ID stops everyone.
func (c *Chat) SetTyping(who Typist, on bool) {
	if !on && who == (Typist{}) {
		c.Typing = nil
		return
	}
	i := slices.IndexFunc(c.Typing, func(t Typist) bool { return t.ID == who.ID && (who.ID != "" || t.Name == who.Name) })
	switch {
	case on && i < 0:
		c.Typing = append(slices.Clip(c.Typing), who)
	case on:
		c.Typing = slices.Clone(c.Typing)
		c.Typing[i] = who // their name may have resolved since
	case i >= 0:
		c.Typing = slices.Delete(slices.Clone(c.Typing), i, i+1)
	}
	if len(c.Typing) == 0 {
		c.Typing = nil
	}
}

// Message text shows a resolved @mention as "\u2068@Name\u2069" (Unicode
// isolate marks, invisible). A mark right after U+2068 says whom it notifies.
const (
	// MentionNotifies marks a mention that notifies you: of you, or @all.
	MentionNotifies = '\u2063'
	// MentionAdmins marks "@admin", which notifies the group's admins.
	MentionAdmins = '\u2062'
	// MentionGroup marks a name for people picked by hand ("@Tim frontend")
	// that notifies others. One that notifies you is MentionNotifies.
	MentionGroup = '\u2061'
)

// ForMe reports whether m, as a backend resolved it, mentions you (or
// everyone) or replies to one of your messages. meID is your JID, which a
// reply's SenderID may hold when its Sender isn't "You".
func (m *Message) ForMe(meID string) bool {
	return m.forMe(meID, false)
}

// Unread looks through ms, oldest first, for the newest n that others sent:
// the oldest of them, those that are ForMe, and how many of n are older than
// ms.
func Unread(ms []*Message, meID string, n int) (first string, forMe []string, left int) {
	for i := len(ms) - 1; i >= 0 && n > 0; i-- {
		m := ms[i]
		if m.FromMe || m.Kind == KindSystem {
			continue
		}
		n--
		if first = m.ID; m.ForMe(meID) {
			forMe = append(forMe, m.ID)
		}
	}
	slices.Reverse(forMe)
	return first, forMe, n
}

// ForMeBut is ForMe leaving out "@all" (Mute @all mentions).
func (m *Message) ForMeBut(meID string, all bool) bool { return m.forMe(meID, all) }

// AllMention is how a backend writes "@all" in message text.
const AllMention = "\u2068" + string(MentionNotifies) + "@all\u2069"

func (m *Message) forMe(meID string, skipAll bool) bool {
	t := m.Text
	if skipAll {
		t = strings.ReplaceAll(t, AllMention, "")
	}
	if strings.ContainsRune(t, MentionNotifies) {
		return true
	}
	q := m.Quote
	return q != nil && (q.Sender == "You" || q.SenderID != "" && q.SenderID == meID)
}

// Draft is an outgoing text message.
type Draft struct {
	Text string
	// Reply is the message being answered, or nil.
	Reply *Message
	// Mentions are the JIDs of people @mentioned in Text, which refers to
	// them as "@<user part of the JID>".
	Mentions []string
	// MentionAll means Text contains "@all", which notifies every member.
	MentionAll bool
	// MentionAdmins means Text contains "@<group JID>", shown as "@admin";
	// Mentions then lists the group's admins.
	MentionAdmins bool
	// MentionChat, when set, means Text contains "@<chat JID>", shown as
	// "@" + MentionChat: a snippet's {mention} without a reply, which
	// notifies no one, or a custom mention, which notifies those in Mentions.
	MentionChat string
	// GroupNames are the names of further custom mentions (or "admin"),
	// when the group's own JID already shows another: Text shows the i-th
	// as "@" + GroupNameJID(chat, i+1), and Mentions lists whom they notify.
	GroupNames []string
	// GroupPeople are whom each of those names notifies, in their order:
	// the chat's own JID's (MentionAdmins or MentionChat) first, then each
	// of GroupNames'. Mentions lists them all too. With two names or more,
	// or a name beside someone mentioned by name, the message says whose
	// they are (JoinMentions).
	GroupPeople [][]string
	// Link is the preview of a link in Text to send with it, or nil, and
	// LinkThumb its picture (a small JPEG).
	Link      *LinkPreview
	LinkThumb []byte
	// LinkImage is the picture big, for the wide card WhatsApp shows above
	// the title, or empty.
	LinkImage LinkImage
	// ViewOnce sends the text as a view once message: WhatsApp shows it
	// to the others once, and only on their phones.
	ViewOnce bool
	// ID is the ID the message gets (NewMessageID), for Send and SendFile:
	// a client on another computer shows it before the account's computer
	// answers. "" gives it a fresh one.
	ID string
}

// NewMessageID makes a message ID as WhatsApp's linked devices do.
func NewMessageID() string {
	var b [9]byte
	_, _ = rand.Read(b[:])
	return "3EB0" + strings.ToUpper(hex.EncodeToString(b[:]))
}

// QuoteOf returns the quote a reply to r shows, or nil for a nil r.
func QuoteOf(r *Message) *Quote {
	if r == nil {
		return nil
	}
	name := r.Sender
	if r.FromMe {
		name = ""
	}
	if r.Whole != nil {
		q := &Quote{ID: r.Album, Sender: name, SenderID: r.SenderID, Album: true}
		q.Text, q.Media = r.Whole.Text()
		return q
	}
	q := &Quote{ID: r.ID, Sender: name, SenderID: r.SenderID, Text: r.Text, Media: r.Media, Round: r.Round,
		Status: r.ChatID == "status@broadcast"}
	if r.Kind == KindViewOnce {
		q.Text, q.ViewOnce = "", true
	}
	return q
}

// Shown is the draft's text as it shows in the chat once sent, the names
// of those it mentions in it. info is the chat's, for the members' names,
// or nil.
func (d Draft) Shown(chatID string, info *ChatInfo) string {
	mark := func(sign rune, name string) string {
		if sign == 0 {
			return "\u2068@" + name + "\u2069"
		}
		return "\u2068" + string(sign) + "@" + name + "\u2069"
	}
	txt := d.Text
	if d.MentionAll {
		txt = strings.ReplaceAll(txt, "@all", mark(MentionNotifies, "all"))
	}
	// Before the chat's own: demo IDs have no server, so "@work" starts "@work-1@".
	for i, name := range d.GroupNames {
		sign := MentionGroup
		if name == "admin" {
			sign = MentionAdmins
		}
		txt = strings.ReplaceAll(txt, "@"+GroupNameJID(chatID, i+1), mark(sign, name))
	}
	if d.MentionAdmins {
		txt = strings.ReplaceAll(txt, "@"+chatID, mark(MentionAdmins, "admin"))
	}
	if d.MentionChat != "" {
		txt = strings.ReplaceAll(txt, "@"+chatID, mark(MentionGroup, d.MentionChat))
	}
	if info != nil {
		for _, m := range info.Members {
			user, _, _ := strings.Cut(m.ID, "@")
			for _, id := range d.Mentions {
				if id == m.ID {
					txt = strings.ReplaceAll(txt, "@"+user, mark(0, m.Name))
				}
			}
		}
	}
	return txt
}

// Scheduled is a message WhatsApp holds until its time (Backend.Schedule):
// it went to the others already, encrypted, and the server gives them its
// key then. Its sender's phone and linked devices list it until then.
type Scheduled struct {
	ID, ChatID string
	At         time.Time
	// Created is when it was scheduled (or came here), zero when not
	// known: the chat notes it then ("You scheduled a message").
	Created time.Time
	// Draft is what it sends, as Schedule took it (Reply holds the ID of
	// the message it answers, and nothing else), and Shown its text as
	// typed, mentions as "@Name". Both are empty for one scheduled on
	// another device: only that device knows what it says (Elsewhere).
	Draft     Draft
	Shown     string
	Elsewhere bool
	// Media is the file it sends (MediaNone for a text), with Text its
	// caption: FileName a document's name, Thumb a photo's or video's
	// small JPEG, when known.
	Media    Media
	FileName string
	Thumb    []byte
}

// Text is what a scheduled message's bubble says.
func (s *Scheduled) Text() string {
	if s.Shown != "" {
		return s.Shown
	}
	return s.Draft.Text
}

// The times WhatsApp lets a message be scheduled for: at least
// ScheduleMin from now (to the minute) and at most ScheduleMax.
const (
	ScheduleMin = 10 * time.Minute
	ScheduleMax = 14 * 24 * time.Hour
)

// ScheduleMaxPerChat is how many messages WhatsApp holds for a chat at once.
const ScheduleMaxPerChat = 30

// GroupNameJID is the JID that a message's text mentions, as "@<JID>", for
// the n-th name it gives a group (@admin, custom mentions): the group's own
// for n = 0, and one made up from it for the others, since WhatsApp shows
// one name for each JID. A made-up one is the group's digits with n after
// them: WhatsApp takes a group ID of up to 20 digits without a leading zero
// (an old group's "<digits>-<10 digits>" only with that timestamp), and
// today's groups have 18, so it's no one's group. Tapping it says you aren't
// in it: WhatsApp opens the group a mention's JID names, and these can't
// name the group itself.
func GroupNameJID(chat string, n int) string {
	if n <= 0 {
		return chat
	}
	user, server, _ := strings.Cut(chat, "@")
	suffix := strconv.Itoa(n)
	base := strings.ReplaceAll(user, "-", "")
	if over := len(base) + len(suffix) - maxGroupDigits; over > 0 {
		base = base[min(over, len(base)):]
	}
	return strings.TrimLeft(base+suffix, "0") + "@" + server
}

// maxGroupDigits is the most digits WhatsApp takes in a group's ID.
const maxGroupDigits = 20

// maxGroupNames bounds the names one message gives a group, for
// IsGroupNameJID.
const maxGroupNames = 100

// IsGroupNameJID reports whether jid is one of chat's GroupNameJIDs.
func IsGroupNameJID(jid, chat string) bool {
	if jid == chat {
		return true
	}
	for n := 1; n < maxGroupNames; n++ {
		if jid == GroupNameJID(chat, n) {
			return true
		}
	}
	return false
}

// MentionSeparator splits a message's mentioned JIDs into the people of
// each group mention (@admin, custom mentions): WhatsApp's protobuf lists
// whom a message notifies, not whose name notifies them. It's a LID no
// account has, so it notifies no one.
const MentionSeparator = "0@lid"

// JoinMentions lists a message's mentioned JIDs so that they say whose they
// are: the people it names itself (direct), then for each group mention in
// the order of the context's GroupMentions a MentionSeparator and its
// people. Someone in two of them is listed under both.
func JoinMentions(direct []string, groups [][]string) []string {
	out := slices.Clone(direct)
	for _, g := range groups {
		out = append(out, MentionSeparator)
		out = append(out, g...)
	}
	return out
}

// SplitMentions reads mentioned JIDs that JoinMentions listed for a message
// with n group mentions. ok is false when they don't say whose they are
// (another client's, or a message with no group mention): direct are then
// all of them. A separator never appears in direct or in the groups.
func SplitMentions(jids []string, n int) (direct []string, groups [][]string, ok bool) {
	seps := 0
	for _, j := range jids {
		if j == MentionSeparator {
			seps++
		}
	}
	if n == 0 || seps != n {
		return slices.DeleteFunc(slices.Clone(jids), func(j string) bool { return j == MentionSeparator }), nil, false
	}
	g := -1
	for _, j := range jids {
		switch {
		case j == MentionSeparator:
			groups = append(groups, nil)
			g++
		case g < 0:
			direct = append(direct, j)
		default:
			groups[g] = append(groups[g], j)
		}
	}
	return direct, groups, true
}

// LinkImage is a link preview's big picture: a JPEG, W x H.
type LinkImage struct {
	Data []byte
	W, H int
}

// Attachment is a file to send.
type Attachment struct {
	Path string
	// Media is how it is sent: MediaImage, MediaVideo, MediaGIF (an MP4
	// that plays muted and looping), MediaAudio, MediaVoice (a recorded
	// voice message) or MediaDocument (any file, as is).
	Media Media
	// Quality is how a photo is scaled and compressed.
	Quality Quality
	// ViewOnce sends a photo or video that can be opened only once.
	ViewOnce bool
	// Zap sends a photo or video as a Zap (Message.Zap): it opens once,
	// for a day.
	Zap bool
	// Album puts a photo or video in the album NewAlbum opened.
	Album string
	// Thumb is a GIF's still picture, a small JPEG, and W and H its size.
	Thumb []byte
	W, H  int
	// Klipy marks a GIF found on KLIPY, which WhatsApp credits.
	Klipy bool
	// Seconds and Waveform are a recorded voice message's (MediaVoice,
	// an OGG Opus file): its length and loudness, as Message has them.
	// The file is read as it is sent and may be deleted afterwards.
	Seconds  int
	Waveform []byte
	// Fields, the protocol's JSON of its media message, are set over what
	// the file says: a script's own mimetype, thumbnail or page count.
	Fields string
}

// Whisper is what /whisper sends to some of a group's members only: a
// message for each of its Parts, each leaving a local record in the chat.
type Whisper struct {
	ChatID string
	// Targets are the members it goes to.
	Targets []string
	// Reply is the message the first part quotes, or nil.
	Reply *Message
	Parts []WhisperPart
}

// WhisperPart is one message of a whisper: text, or a file with a caption.
type WhisperPart struct {
	// Text is the text, or the file's caption, and Mentions the JIDs
	// @mentioned in it, as in a Draft.
	Text     string
	Mentions []string
	// File is the file it sends, or nil for text. Albums aren't kept: each
	// file goes as a message of its own.
	File *Attachment
}

// Quality is the size a photo is sent at.
type Quality int

const (
	// QualityStandard fits a photo in 1600 px, compressed: small and
	// quick to send, like WhatsApp's default.
	QualityStandard Quality = iota
	// QualityHD fits it in 4096 px, less compressed.
	QualityHD
	// QualityRaw sends a JPEG or PNG file as it is.
	QualityRaw
)

// Poll is a poll to send.
type Poll struct {
	Question string
	Options  []string
	// Multiple lets voters pick more than one option.
	Multiple bool
	// HideVoters hides who voted for what: everyone sees only the counts.
	HideVoters bool
	// End is when voting closes; zero means never.
	End time.Time
}

// NewEvent is an event to send.
type NewEvent struct {
	Name, Description string
	// Start is when it begins; End is zero when it has no set end.
	Start, End time.Time
	// Place is where it is, as typed, or "".
	Place string
	// AllowGuests lets those invited bring others.
	AllowGuests bool
}

// ChatList is a custom chat list ("Add to list").
type ChatList struct {
	ID, Name string
	Chats    []string
}

// Member is a group participant, as listed in the group info panel.
type Member struct {
	ID   string
	Name string
	// Contact is the name you saved them under (or their business's name),
	// Push the name they gave themselves, and Phone their formatted phone
	// number, each when known. Name is the first of Contact, "~Push" and
	// Phone. The member list and the pickers that find people as you type
	// use them.
	Contact, Push, Phone string
	// Admin is set for SuperAdmin too, who is usually who made the group.
	Admin, SuperAdmin bool
	Me                bool
	// Label is the member tag they gave themselves in the group ("QA"),
	// shown under their name; "" for none.
	Label string
	// ShowAdmin is set when an admin turned on Show admin tag in chat:
	// only then do their messages get the Admin pill (it's off by default).
	ShowAdmin bool `json:",omitempty"`
	// AltID is their other ID (the phone number's JID beside a LID), which
	// their messages may carry as SenderID instead of ID.
	AltID string `json:",omitempty"`
}

// ChatInfo is what the contact or group info panel shows.
type ChatInfo struct {
	ID      string
	Name    string
	IsGroup bool
	// About is a contact's "about" text or a group's description.
	About string
	// AboutSet is when a contact set their about text (zero when unknown).
	AboutSet time.Time
	// Phone is a contact's formatted phone number.
	Phone string
	// Push is the name a contact you haven't saved gave themselves, when known.
	Push string
	// Members lists group participants: you first, then admins, then the rest.
	Members []Member
	// Created and CreatedBy describe who made a group and when ("you" or a name).
	Created   time.Time
	CreatedBy string
	// Disappearing is the disappearing-messages timer in seconds (0 = off).
	Disappearing uint32
	// Announce means only a group's admins can send messages, and Locked
	// that only they can edit its info. AdminsAdd means only they can add
	// members, and Approval that they approve who joins.
	Announce, Locked    bool
	AdminsAdd, Approval bool
	// AdminsShare means only admins may share the group's recent messages
	// with people they add (Send message history off). ShareKnown says
	// whether the group's node said either way.
	AdminsShare, ShareKnown bool
	// LimitSharing is WhatsApp's Advanced chat privacy: nobody in the chat
	// may export it or have its media saved to their phone automatically.
	// LimitSharingSet is when it last changed (zero when never seen).
	LimitSharing    bool
	LimitSharingSet time.Time

	// The rest describes contacts only.

	// Business is a business account's profile, or nil for a person.
	Business *Business
	// Blocked reports whether you blocked the contact.
	Blocked bool
	// Common lists the groups you share with the contact.
	Common []CommonGroup
}

// Business is a business account's public profile.
type Business struct {
	// Name is the verified business name.
	Name        string
	Category    string
	Description string
	Address     string
	Email       string
	Websites    []string
	// TimeZone is the IANA zone that Hours are in ("" when unknown).
	TimeZone string
	Hours    []BusinessHours
}

// BusinessHours is when a business is open on one day of the week.
type BusinessHours struct {
	Day time.Weekday
	// Mode is "open_24h", "appointment_only" or "specific_hours".
	Mode string
	// Open and Close are minutes after midnight, for specific hours.
	Open, Close int
}

// Contact is a saved contact who is on WhatsApp.
type Contact struct {
	ID    string // the one-to-one chat ID
	Name  string
	Phone string // formatted, when known
	About string // their about text, when known
	// Inactive marks a blocked account that WhatsApp says is no longer
	// active (Settings > Privacy > Blocked contacts' "Inactive").
	Inactive bool
}

// NewGroup is a group to create.
type NewGroup struct {
	Name    string
	Members []string // one-to-one chat IDs; you are added anyway
	// Photo is the group's picture, a JPEG, or nil.
	Photo []byte
	// Disappearing is the disappearing-messages timer in seconds (0 = off).
	Disappearing uint32
	// Community makes it a community (with no members yet: WhatsApp
	// makes its announcements group); About is its description.
	Community bool
	About     string
	// Permissions, off by default like WhatsApp's: Locked lets only admins
	// edit the group's settings, Announce only admins send, AdminsAdd only
	// admins add members, and Approval has admins approve who joins.
	Locked, Announce, AdminsAdd, Approval bool
}

// CommonGroup is a group you share with a contact.
type CommonGroup struct {
	ID   string
	Name string
	// Community and CommunityID name the community the group belongs to,
	// if any.
	Community, CommunityID string
	// Members lists the members like the group's header does.
	Members string
}

// StatusUpdate is one status post.
type StatusUpdate struct {
	SenderID, Sender string // author, also for updates in a group
	FileType         string
	FromMe           bool
	Duration         int
	ID               string
	Media            Media
	Text             string
	Thumb            []byte
	// Background is the ARGB color behind a text status.
	Background uint32
	Time       time.Time
	Viewed     bool
	// Revoked is when its poster deleted it, for an update kept with
	// PrefKeepDeleted; zero otherwise.
	Revoked time.Time
	// Audience is the name of the audience its poster shared it with, and
	// AudienceEmoji that audience's emoji, when they chose one of their own
	// (close friends or a custom audience); empty otherwise.
	Audience, AudienceEmoji string
	// Views is how many people saw it, for one of your own (their read
	// receipts; Backend.StatusViews lists them).
	Views int
	// MentionChat and MentionMsg are the message that says it mentioned
	// you or a group of yours ("Mentioned privately"); empty when it
	// mentioned neither.
	MentionChat, MentionMsg string
	// Liked is set on someone else's update once you liked it.
	Liked bool
	// Song is the song its poster added, or nil.
	Song *Song
	// Channel is the channel post it shares, which the viewer's View
	// channel opens, or nil; CardArea is where its picture shows the
	// post's card, which opens the channel too, as fractions of the
	// picture (left, top, right, bottom), or zero.
	Channel  *ChannelOrigin
	CardArea [4]float64
	// Reshare is set on someone else's update that you may share to your
	// own status (Backend.ReshareStatus): its poster allowed sharing
	// (featureEligibilities.canBeReshared), or it mentioned you privately.
	Reshare bool
}

// Song is a song added to a status update.
type Song struct {
	Artist, Title string
	Explicit      bool
}

// StatusViewer is someone who saw one of your status updates.
type StatusViewer struct {
	ID, Name string
	At       time.Time
	// Reaction is the emoji they reacted with (a like is a heart), or "".
	Reaction string
}

// StatusReply is a reply to one of your status updates: a message in the
// chat with whoever sent it.
type StatusReply struct {
	ID, Name string // who replied
	Msg      *Message
}

// StatusViews is who saw one of your status updates, the latest first,
// and the replies it got, the oldest first.
type StatusViews struct {
	Viewers []StatusViewer
	Replies []StatusReply
}

// StatusThread is everything one contact posted in the last 24 hours,
// oldest first.
type StatusThread struct {
	ID    string // poster or group JID
	Group bool
	Name  string
	Mine  bool
	Muted bool // hidden: listed apart, under Hidden (MuteStatus)
	// Unlisted threads show nowhere: the updates of someone who isn't a
	// saved contact that mentioned you or a group of yours, which only
	// the mention's card opens.
	Unlisted bool
	Updates  []*StatusUpdate
}

// Last returns the newest update.
func (t *StatusThread) Last() *StatusUpdate { return t.Updates[len(t.Updates)-1] }

// Latest returns the newest update its poster hasn't deleted, or the
// newest of all when they deleted every one (kept with PrefKeepDeleted).
// The status list shows it, as WhatsApp shows what's left.
func (t *StatusThread) Latest() *StatusUpdate {
	for i := len(t.Updates) - 1; i >= 0; i-- {
		if t.Updates[i].Revoked.IsZero() {
			return t.Updates[i]
		}
	}
	return t.Last()
}

// StatusPost is a status update to post: Text on a Background color, or
// a photo or video (File) with Text as its caption, or a forward.
type StatusPost struct {
	GroupID    string // empty for a personal status
	Text       string
	Background uint32 // ARGB, for text
	// Font is a text status's typeface, as the protocol numbers them
	// (0 the system's, 2 a script, 6 bold, 10 a typewriter).
	Font int32
	File *Attachment
	// Share is set when File is a picture of a channel's post's card,
	// shared as phones share one. File is then the backend's to remove.
	Share *StatusShare
}

// StatusShare is a channel's post shared to your status as phones share
// it: a picture of the post's card (StatusPost.File) that the post's video
// plays on, when it's a video or GIF, or its animated sticker, over Base.
// Card is where the card is on the picture, which opens the channel, and
// Media where the video or sticker goes, each as fractions of the picture
// (left, top, right, bottom).
type StatusShare struct {
	Post        *Message
	Card, Media [4]float64
	// Radius is how round the corners of the card's picture are, as a
	// fraction of the picture's width: the video is cut to them.
	Radius float64
	// Base is the card without the post's animated sticker, a temporary
	// file the backend removes; "" for other posts.
	Base string
}

// StatusAudience is who sees your status updates.
type StatusAudience int

const (
	AudienceContacts StatusAudience = iota // all your contacts
	AudienceExcept                         // your contacts except some
	AudienceOnly                           // only some contacts
	AudienceClose                          // your close friends
	AudienceList                           // one of your own audiences (StatusPrivacy.ListID)
)

// StatusList is an audience of your own: a name and an emoji, which the
// people in it see on your status updates, and the people. A new one has
// no ID until SetStatusPrivacy gives it one; StatusPrivacy.ListID "" then
// chooses it.
type StatusList struct {
	ID, Name, Emoji string
	Members         []string // one-to-one chat IDs
}

// StatusPrivacy is your status privacy setting. Count is how many people
// the chosen audience holds (none for AudienceContacts).
//
// Editable is set once your phone has synced the whole setting: the people
// of every audience and your own audiences. Only then can it be changed
// (SetStatusPrivacy); before, only Audience and Count are known.
type StatusPrivacy struct {
	Audience StatusAudience
	Count    int
	Editable bool
	ListID   string // the chosen audience, for AudienceList
	// The people of each audience, as one-to-one chat IDs.
	Except, Only, Close []string
	Lists               []StatusList
	// Unknown lists the audiences (AudienceExcept, AudienceOnly,
	// AudienceClose) whose people the phone hasn't synced yet: it names
	// only the chosen audience's. Setting one replaces the phone's.
	Unknown []StatusAudience
}

// Knows reports whether the people of an audience are known.
func (p *StatusPrivacy) Knows(a StatusAudience) bool { return !slices.Contains(p.Unknown, a) }

// List returns the audience of your own with that ID, or nil.
func (p *StatusPrivacy) List(id string) *StatusList {
	for i := range p.Lists {
		if p.Lists[i].ID == id {
			return &p.Lists[i]
		}
	}
	return nil
}

// Viewed reports whether every update has been seen. Updates their poster
// deleted (kept with PrefKeepDeleted) don't count, unless they all were.
func (t *StatusThread) Viewed() bool {
	kept := false
	for _, u := range t.Updates {
		if u.Revoked.IsZero() {
			kept = true
			if !u.Viewed {
				return false
			}
		}
	}
	if kept {
		return true
	}
	for _, u := range t.Updates {
		if !u.Viewed {
			return false
		}
	}
	return true
}

// Channel is a WhatsApp channel (newsletter), followed or suggested.
type Channel struct {
	ID          string
	Name        string
	Description string
	// Invite is the code of the channel's link,
	// https://whatsapp.com/channel/<Invite>; "" when not known.
	Invite    string
	Verified  bool
	Followers int
	Following bool
	// Owner is set for a channel you own or administer: you can post in it.
	Owner   bool
	Muted   bool
	Created time.Time
	Unread  int
	Time    time.Time
	Last    *Message
}

// ChannelLink is the link of a channel whose invite code is code.
func ChannelLink(code string) string { return "https://whatsapp.com/channel/" + code }

// Community groups its linked groups. Announcements is the announcement
// group's JID; Groups are the other linked groups the user is in.
type Community struct {
	ID            string
	Name          string
	Announcements string
	Groups        []string
}

// ConnState is the backend's connection/login state.
type ConnState int

const (
	StateStarting   ConnState = iota
	StateQR                   // waiting for the user to scan Code
	StateQRExpired            // QR codes ran out; Backend.Retry shows new ones
	StateConnecting           // logged in, connecting
	StateOnline               // logged in and connected
	StateOffline              // logged in, connection lost (reconnecting)
	StateError                // unrecoverable; see ConnEvent.Err
)

// LoggedIn reports whether the main chat UI should be shown.
func (s ConnState) LoggedIn() bool {
	return s == StateConnecting || s == StateOnline || s == StateOffline
}

// Event is something the backend reports to the UI.
type Event interface{ isEvent() }

// ConnEvent reports a connection or login state change.
type ConnEvent struct {
	State ConnState
	QR    string // pairing code to render, for StateQR
	Err   string // for StateError
	Me    string // own display name, when known
	MeID  string // own JID, when known
}

// ChatsEvent replaces the whole chat list, e.g. after a history sync chunk.
type ChatsEvent struct{ Chats []*Chat }

// ChatEvent inserts or updates one chat.
type ChatEvent struct{ Chat *Chat }

// MessagesEvent says that a chat's messages may be others than those the
// backend gave before, for one that uses another computer's account and
// was away from it: the open chat reads them again.
type MessagesEvent struct{ ChatID string }

func (MessagesEvent) isEvent() {}

// PrefsEvent says that preferences changed elsewhere: those of an account
// of another computer that are the account's.
type PrefsEvent struct{}

func (PrefsEvent) isEvent() {}

// BotsEvent says that the account's bots changed (package bot): one was
// saved, removed or switched, maybe on another computer. From an account of
// another computer it also says that they did something.
type BotsEvent struct{}

func (BotsEvent) isEvent() {}

// MessageEvent inserts or updates a message (matched by ID).
type MessageEvent struct {
	Msg *Message
	// New marks a message that just arrived, which may notify: not one
	// from history, an edit, a reaction or one seen before.
	New bool
}

// ReceiptEvent upgrades the receipt of outgoing messages, or marks pending
// ones Failed.
type ReceiptEvent struct {
	ChatID  string
	IDs     []string
	Receipt Receipt
}

// MessageInfo is the "Message info" of one of your messages: when each
// person it went to got it, read it and, for a voice message, played it.
type MessageInfo struct {
	// Receipts are those who got it, earliest reader first, then earliest
	// delivery.
	Receipts []PersonReceipt
	// Members is how many people it went to (the group's members other
	// than you), so that the rest are still to come; 1 in a chat with
	// one person.
	Members int
}

// PersonReceipt is when one person got and read a message. A zero time
// means not yet.
type PersonReceipt struct {
	ID, Name                string
	Delivered, Read, Played time.Time
}

// TypingEvent reports that someone started or stopped typing.
type TypingEvent struct {
	ChatID string
	Who    string
	WhoID  string // in groups
	Typing bool
}

// PresenceEvent updates a chat's header subtitle: Text ("online", a group's
// members), or when they were last seen.
type PresenceEvent struct {
	ChatID   string
	Text     string
	LastSeen time.Time
}

// SyncStage is what a history sync is at.
type SyncStage int

const (
	SyncNone  SyncStage = iota
	SyncChats           // the chats, with their latest messages
	SyncOlder           // their older messages
)

// SyncEvent reports the progress of a new link's history sync.
type SyncEvent struct {
	Stage   SyncStage
	Percent int // 0–100, of the stage
	// Waiting means the phone stopped sending for now: it has to be open.
	Waiting bool
	// Done ends the sync; below 100% the phone never sent the rest.
	Done bool
}

// CatchUpEvent reports how many of the messages missed while offline came
// and were stored: Done of Total. Zeros mean the catch-up was cut short
// (the connection was lost). It's over too at Done == Total.
type CatchUpEvent struct{ Done, Total int }

// CaughtUpEvent reports that the backend, once connected, has received
// everything WhatsApp kept for it while it was offline. It comes once per
// connection.
type CaughtUpEvent struct{}

// AvatarEvent reports that the profile picture of ID became available.
type AvatarEvent struct{ ID string }

// MediaEvent reports that a message's media finished downloading.
type MediaEvent struct {
	ChatID, MsgID string
	Failed        bool // the download failed; a NoticeEvent says why
}

// Transfer is a message's file on its way, uploading or downloading.
type Transfer struct {
	ChatID, MsgID string
	Upload        bool
	// Done and Total count bytes. Total is 0 until it starts moving: it
	// waits for others, or its file is being encrypted.
	Done, Total int64
	// Left is about how long the rest takes; 0 while that isn't known.
	Left time.Duration
}

// Percent is how far the transfer has got, from 0 to 100.
func (t Transfer) Percent() int {
	if t.Total <= 0 {
		return 0
	}
	return int(min(100, max(0, t.Done)*100/t.Total))
}

// TransferEvent reports that a transfer started, got further or ended
// (End). A download's MediaEvent comes before its end.
type TransferEvent struct {
	Transfer
	End bool
}

// LabelEvent reports that a group member changed the label beside their
// name (Message.SenderLabel). Members holds their IDs, LID and phone JID.
type LabelEvent struct {
	ChatID  string
	Members []string
	Label   string
	// ShowAdmin: they turned on Show admin tag in chat.
	ShowAdmin bool
}

// InfoEvent reports that the info panel details of a chat changed.
type InfoEvent struct{ ChatID string }

// StatusEvent reports that the status list changed.
type StatusEvent struct{}

// ReactionNoticeEvent says someone just reacted to a message of yours, or
// to your status, for the notifications that WhatsApp shows of them.
type ReactionNoticeEvent struct {
	ChatID, MsgID string
	From          string // who reacted, by name
	Emoji         string
	Msg           *Message // the message reacted to; nil for a status
	Status        bool     // a reaction to your status; ChatID is status@broadcast
	Time          time.Time
}

// ChatLockEvent reports that the Chat lock's settings changed.
type ChatLockEvent struct{}

// ChatLock is the phone's Chat lock settings. Linked devices open Locked
// chats only with the secret code.
type ChatLock struct {
	// Code says a secret code is set; without one Locked chats don't
	// open here.
	Code bool
	// Hide hides the Locked chats row: typing the secret code in the
	// chat list's search opens them.
	Hide bool
}

// ChannelsEvent reports that the followed or suggested channels changed.
type ChannelsEvent struct{}

// ChannelCreatedEvent answers CreateChannel: the new channel's ID, or Err.
// A ChannelsEvent listing it comes first.
type ChannelCreatedEvent struct {
	ID  string
	Err string
}

// OlderEvent reports that messages older than the oldest stored ones of a
// chat arrived (a channel's earlier posts), so the chat can page further
// back.
type OlderEvent struct{ ChatID string }

// ListsEvent says the custom chat lists or the chats in them changed;
// Backend.Lists has them.
type ListsEvent struct{}

// CommunitiesEvent reports that the community structure changed.
type CommunitiesEvent struct{}

// StickersEvent reports that the recent or favourite stickers changed, or
// the packs added to the picker.
type StickersEvent struct{}

// StickerPackEvent brings a sticker pack Backend.OpenStickerPack loaded:
// its details and stickers, or Err.
type StickerPackEvent struct {
	ID       string // as the message's Pack named it
	Pack     *StickerPack
	Stickers []*Message
	Err      string
}

// NoticeEvent is a short message for a toast ("Saved to Downloads").
type NoticeEvent struct{ Text string }

// ScheduledEvent says the messages scheduled in a chat changed.
type ScheduledEvent struct{ ChatID string }

// GalleryKind is what Backend.Gallery lists.
type GalleryKind int

const (
	GalleryMedia   GalleryKind = iota // photos, videos and GIFs
	GalleryDocs                       // documents
	GalleryLinks                      // messages with web links
	GalleryStarred                    // starred messages
)

// GalleryQuery asks Backend.Gallery for a page of a chat's (or, with
// ChatID "", every chat's) media, documents, links or starred messages.
type GalleryQuery struct {
	Kind   GalleryKind
	ChatID string
	// Text keeps the messages whose SearchKey (or file name) contains its.
	Text string
	// Oldest lists the oldest first instead of the newest.
	Oldest bool
	// From keeps the messages you sent (GalleryMine) or others sent
	// (GalleryOthers); GalleryAll keeps both.
	From GalleryFrom
	// Largest lists the biggest files first, newest first among equals.
	Largest bool
	// Offset and Limit pick the page.
	Offset, Limit int
}

// GalleryFrom is whose messages a GalleryQuery keeps.
type GalleryFrom int

const (
	GalleryAll GalleryFrom = iota
	GalleryMine
	GalleryOthers
)

// GalleryEvent brings a page of Backend.Gallery. More reports that there
// are more after it.
type GalleryEvent struct {
	Query GalleryQuery
	Msgs  []*Message
	More  bool
}

// MediaSummaryEvent answers Backend.MediaSummary: how many media, links
// and documents a chat has, and its newest pictures with a preview.
type MediaSummaryEvent struct {
	ChatID string
	Count  int
	Media  []*Message
}

// SecurityCodeEvent answers Backend.SecurityCode: the 60 digit code that
// both sides of a chat see, or Err.
type SecurityCodeEvent struct {
	ChatID, Code, Err string
}

// MemberChange is a group member joining, leaving or changing role.
type MemberChange struct {
	Time time.Time
	// Name is whose membership changed, and By who did it ("" when they
	// did it themselves or it isn't known).
	Name, By string
	Action   MemberAction
}

// MemberAction is what a MemberChange did.
type MemberAction int

const (
	MemberJoined MemberAction = iota
	MemberLeft
	MemberAdded
	MemberRemoved
	MemberPromoted
	MemberDemoted
)

// SearchEvent brings the results of Backend.SearchMessages.
type SearchEvent struct {
	ChatID, Query string
	Msgs          []*Message
}

// PhoneEvent answers Backend.LookupPhone. ID is the number's chat ID, or
// "" when it isn't on WhatsApp; Err is set when the check failed.
type PhoneEvent struct {
	Phone string // as passed to LookupPhone
	ID    string
	Name  string // a name to show, when known
	Err   string
}

// LinkKind is a kind of WhatsApp link only the server can resolve
// (Backend.ResolveLink).
type LinkKind int

const (
	LinkChannel  LinkKind = iota // a channel's invite: https://whatsapp.com/channel/<code>, or its JID
	LinkBusiness                 // a business's message link: https://wa.me/message/<code>
	LinkContact                  // a contact's QR link: https://wa.me/qr/<code>
)

// LinkEvent answers Backend.ResolveLink. ID is the chat (a person or a
// business) or the channel the link leads to, and Name a name to show.
// Text is what a business link puts in the composer. Channel describes a
// channel's, with its Description. Err is set when it couldn't resolve.
type LinkEvent struct {
	Kind        LinkKind
	Code        string // as passed to ResolveLink
	ID, Name    string
	Text        string
	Channel     *Channel
	Description string
	Err         string
}

// GroupCreatedEvent answers Backend.CreateGroup: ChatID is the new group,
// or "" when it couldn't be created (Err says why).
type GroupCreatedEvent struct {
	ChatID string
	Err    string
	// Community says ChatID is a new community's (parent group's) ID.
	Community bool
}

// AccountEvent reports that your profile, privacy settings or blocked
// contacts (Backend.Account) changed.
type AccountEvent struct{}

// GroupAction is what a GroupRequest does.
type GroupAction int

const (
	GroupAdd     GroupAction = iota // add Members
	GroupRemove                     // remove Members
	GroupPromote                    // make Members admins
	GroupDemote                     // dismiss Members as admins
	// GroupAnnounce lets only admins send messages (On), or everyone.
	GroupAnnounce
	// GroupLock lets only admins edit the group's info (On), or everyone.
	GroupLock
	// GroupDescription sets the description to Text ("" removes it).
	GroupDescription
	// GroupLink gets the invite link; On resets it, so the old one stops
	// working.
	GroupLink
	// GroupSendInvite sends Members[0] the Invite that GroupAdd got for them,
	// as a message in your chat with them.
	GroupSendInvite
	// GroupAddMode lets only admins add members (On), or everyone.
	GroupAddMode
	// GroupApproval makes admins approve new members (On), or not.
	GroupApproval
	// GroupShareMode lets only admins send the group's message history to
	// people they add (On), or everyone.
	GroupShareMode
	// GroupName renames the group to Text.
	GroupName
	// GroupPhoto sets the group's picture to Photo (nil removes it).
	GroupPhoto
	// GroupReactions sets the group's default reactions to Reactions (up
	// to six emoji; none brings WhatsApp's back).
	GroupReactions
	// GroupMemberLabel sets your own member tag in the group to Text (at
	// most MemberLabelMax characters; "" removes it). Any member may.
	GroupMemberLabel
)

// MemberLabelMax is how many characters a member tag takes, as WhatsApp's
// clients count them.
const MemberLabelMax = 30

// GroupRequest is a change to a group you administer (Backend.ManageGroup).
type GroupRequest struct {
	// Ref is copied to the GroupEvent that answers the request.
	Ref    string
	ChatID string
	Action GroupAction
	// Members are chat IDs, or for GroupAdd also phone numbers with
	// their country code ("+62 812 5550 1234").
	Members []string
	On      bool
	Text    string
	Invite  *GroupInvite
	// Photo is a square JPEG, for GroupPhoto.
	Photo []byte
	// Reactions are the emoji of GroupReactions.
	Reactions []string
	// ShowAdmin, for GroupMemberLabel, turns on Show admin tag in chat:
	// your messages show the Admin pill.
	ShowAdmin bool
	// ShareHistory, for GroupAdd, shares the group's recent messages with
	// the people added (up to 100 from the last 14 days).
	ShareHistory bool
}

// GroupInvite is an invitation to join a group, which WhatsApp hands out
// when someone's privacy settings don't let you add them.
type GroupInvite struct {
	Code    string
	Expires time.Time
}

// GroupEvent answers Backend.ManageGroup.
type GroupEvent struct {
	Ref    string
	ChatID string
	// Err says why the request failed, or is "".
	Err string
	// Link is the invite link, for GroupLink.
	Link string
	// Members is what happened to each member, for GroupAdd,
	// GroupRemove, GroupPromote and GroupDemote.
	Members []MemberResult
	// Note is said with the result: for GroupAdd with ShareHistory, why
	// the recent messages weren't shared, though the people were added.
	Note string
}

// MemberResult is what a GroupRequest did to one member.
type MemberResult struct {
	ID   string
	Name string
	// Err says why it failed for them, or is "".
	Err string
	// Invite is set when their privacy settings refused GroupAdd; a
	// GroupSendInvite request sends it to them.
	Invite *GroupInvite
}

// GroupPreview is what a group's invite link tells about the group
// before you join it.
type GroupPreview struct {
	ID          string // the group's JID
	Name        string
	Description string
	Created     time.Time
	// Size counts the group's members, and Faces are a few of them (chat
	// IDs) to show.
	Size  int
	Faces []string
	// Approval means an admin must approve your request to join.
	Approval bool
	// Member means you are in the group already.
	Member bool
	// Community means the link is a community's, which this app can't join.
	Community bool
}

// InviteEvent answers Backend.GroupInvite. Group is nil when the link
// can't be used, and Err says why. The group's picture, if it has one,
// is the Avatar of Group.ID by then.
type InviteEvent struct {
	Code  string
	Group *GroupPreview
	Err   string
}

// JoinedEvent answers Backend.JoinGroup: ChatID is the group you joined,
// after a ChatEvent for it; Requested means an admin must approve your
// request first. Err says why it failed.
type JoinedEvent struct {
	Code      string
	ChatID    string
	Requested bool
	Err       string
}

// DeletedEvent reports that messages were removed from a chat (deleted for
// you, or the chat was cleared). IDs is nil when the whole chat was cleared.
type DeletedEvent struct {
	ChatID string
	IDs    []string
}

func (ConnEvent) isEvent()           {}
func (ChatsEvent) isEvent()          {}
func (ChatEvent) isEvent()           {}
func (MessageEvent) isEvent()        {}
func (ScheduledEvent) isEvent()      {}
func (ReceiptEvent) isEvent()        {}
func (TypingEvent) isEvent()         {}
func (PresenceEvent) isEvent()       {}
func (SyncEvent) isEvent()           {}
func (CatchUpEvent) isEvent()        {}
func (CaughtUpEvent) isEvent()       {}
func (AvatarEvent) isEvent()         {}
func (MediaEvent) isEvent()          {}
func (TransferEvent) isEvent()       {}
func (InfoEvent) isEvent()           {}
func (LabelEvent) isEvent()          {}
func (StatusEvent) isEvent()         {}
func (ReactionNoticeEvent) isEvent() {}
func (ChatLockEvent) isEvent()       {}
func (ChannelsEvent) isEvent()       {}
func (ChannelCreatedEvent) isEvent() {}
func (OlderEvent) isEvent()          {}
func (CommunitiesEvent) isEvent()    {}
func (NoticeEvent) isEvent()         {}
func (PhoneEvent) isEvent()          {}
func (LinkEvent) isEvent()           {}
func (GroupCreatedEvent) isEvent()   {}
func (StickersEvent) isEvent()       {}
func (StickerPackEvent) isEvent()    {}
func (DeletedEvent) isEvent()        {}
func (SearchEvent) isEvent()         {}
func (ListsEvent) isEvent()          {}
func (GalleryEvent) isEvent()        {}
func (MediaSummaryEvent) isEvent()   {}
func (SecurityCodeEvent) isEvent()   {}
func (AccountEvent) isEvent()        {}
func (GroupEvent) isEvent()          {}
func (InviteEvent) isEvent()         {}
func (JoinedEvent) isEvent()         {}
func (CallEvent) isEvent()           {}

// StickerSet is a tab of the sticker picker.
type StickerSet int

const (
	StickersRecent   StickerSet = iota // sent recently, from any of the account's devices
	StickersFavorite                   // favourited on any device
	StickersReceived                   // received in chats
)

// PrefHistorySync is the Pref key for how much chat history linking a
// device asks the phone for: HistoryFull, or a number of days (the login
// screen offers 30, 90, 180 and 365). It applies to the next QR code, so
// the UI calls Retry after changing it while a code is shown.
const PrefHistorySync = "history_sync"

// HistoryFull is the PrefHistorySync value for all of the chat history.
const HistoryFull = "full"

// HistoryDefaultDays is the history linking asks for when PrefHistorySync
// is unset.
const HistoryDefaultDays = 90

// PrefGhost is the Pref key of ghost mode (/ghost), on when "on": the
// backend sends no read receipts when chats open or statuses are viewed,
// and shows you offline. Backends watch SetPref for it, so that turning it
// on or off takes effect at once.
const PrefGhost = "ghost"

// PrefKeepDeleted is the Pref key of the "Keep deleted messages" extra
// feature, on when "on": a message deleted for everyone, by you too, keeps
// its content and gets Revoked instead of turning into "This message was
// deleted". So does a status update someone else deletes.
const PrefKeepDeleted = "keep_deleted"

// PrefStatusSharing is the Pref key of Status privacy's Allow sharing, on
// when "on": the status updates you post may be shared by those who see
// them (featureEligibilities.canBeReshared). WhatsApp syncs no such
// setting to linked devices, so the backend follows the account: each
// update your phone posts sets it to what that update allowed. Off until
// one does, or until it's turned on here.
const PrefStatusSharing = "status_sharing"

// PrefViewOnceReplay is the Pref key of the "Replay view once" extra
// feature, on when "on": a view once message opens as often as you like,
// and screenshots of it aren't blocked.
const PrefViewOnceReplay = "view_once_replay"

// PrefPremiumStickers is the Pref key of the "Premium stickers" extra
// feature, on when "on": the sticker picker has a button that sets
// PrefSendPremium, which does nothing without it.
const PrefPremiumStickers = "premium_stickers"

// PrefSendPremium is the Pref key of the sticker picker's premium button,
// on when "on": every sticker sent from here, reactions and forwards too,
// says it's a premium one, as those of WhatsApp's premium packs do. Phones
// then show it as premium, and people without premium can't save it. It gets
// no effect: a premium sticker's is in its file.
const PrefSendPremium = "send_premium"

// ZapLifetime is how long after it was sent a Zap (Message.Zap) opens:
// WhatsApp Web's WAWebInstantsExpiry.
const ZapLifetime = 24 * time.Hour

// ZapExpired reports whether m is a Zap too old to open at now.
func (m *Message) ZapExpired(now time.Time) bool {
	return m.Zap && !m.Time.IsZero() && !now.Before(m.Time.Add(ZapLifetime))
}

// Pref keys of Settings > Chats > Media auto-download: whether media of
// a kind downloads by itself.
const (
	PrefAutoPhotos    = "autodl_photos"    // on unless "off"; pictures download as they show
	PrefAutoHD        = "autodl_hd"        // "on": pictures sent in HD download in HD (Auto-download quality)
	PrefAutoAudio     = "autodl_audio"     // on when "on"; as messages arrive
	PrefAutoVideos    = "autodl_videos"    // on when "on"; as messages arrive
	PrefAutoDocuments = "autodl_documents" // on when "on"; as messages arrive
)

// AutoDownload reports whether media of kind m downloads by itself, as
// pref (Backend.Pref) says. Voice messages always do, as in WhatsApp.
func AutoDownload(pref func(string) string, m Media) bool {
	switch m {
	case MediaImage:
		return pref(PrefAutoPhotos) != "off"
	case MediaVoice:
		return true
	case MediaAudio:
		return pref(PrefAutoAudio) == "on"
	case MediaVideo:
		return pref(PrefAutoVideos) == "on"
	case MediaDocument:
		return pref(PrefAutoDocuments) == "on"
	}
	return false
}

// Backend is everything the UI needs from a WhatsApp connection.
//
// Methods are called from the UI goroutine and must not block for long.
// Backends queue events and call the notify function passed to Start; the UI
// then drains them with Poll on its next frame.
type Backend interface {
	SnippetBackend
	ScriptBackend
	// SendPayload sends a message of any kind, given as the protocol's
	// JSON, to a chat (ChatID, or StatusChat). It returns the
	// message in its pending state. One that doesn't show in the chat, like
	// a reaction or an album's header, has shown false and only what names
	// it (its ID, chat and time).
	SendPayload(chatID, payload string, o PayloadOptions) (m *Message, shown bool, err error)
	// WhenSent calls f once nothing about a message is on its way anymore:
	// the message itself, or what was done to it (an edit, a reaction, a
	// delete...). The error is why the last of it that failed did. f may be
	// called at once, and on any goroutine.
	WhenSent(chatID, msgID string, f func(error))
	// ChatID is the ID of the chat a user, group or channel ID names, or
	// "" when it can't be one: a phone number's ("...@s.whatsapp.net")
	// may have its chat under another.
	ChatID(id string) string
	CallBackend
	Start(notify func())
	Poll() []Event
	Chats() []*Chat
	// Messages returns the newest limit messages of a chat, oldest first.
	Messages(chatID string, limit int) []*Message
	// MessagesBefore returns up to limit messages older than message id,
	// oldest first.
	MessagesBefore(chatID, id string, limit int) []*Message
	// MessagesFrom returns up to limit messages from message id (included)
	// on, oldest first. It returns none when id isn't stored.
	MessagesFrom(chatID, id string, limit int) []*Message
	// FirstUnread is the oldest of the newest n messages others sent in a
	// chat (system messages aren't any), or the oldest at all with fewer
	// stored.
	FirstUnread(chatID string, n int) (id string)
	// UnreadMentions are those of the newest n that mention or reply to you
	// (Message.ForMe), oldest first.
	UnreadMentions(chatID, meID string, n int) (ids []string)
	// PagesAsync reports whether MessagesBefore, MessagesFrom, FirstUnread and
	// UnreadMentions may run on another goroutine while the UI goes on using
	// the backend: the open chat's next page then loads ahead of the scroll,
	// off the UI goroutine.
	PagesAsync() bool
	// MessageAt returns the ID of a chat's first message sent at or after
	// at, or of its newest when none was ("" with none at all), and when
	// its oldest stored message was sent (zero with none): chat search's
	// date button jumps there, and says how far back it can search.
	MessageAt(chatID string, at time.Time) (id string, oldest time.Time)
	// SearchMessages looks in the background for up to limit messages of
	// a chat whose SearchKey contains the query's, newest first. A
	// SearchEvent brings the results; a new search cancels the last one.
	// An empty chatID searches every chat but channels (the chat list's
	// search), apart from the search of one chat.
	SearchMessages(chatID, query string, limit int)
	// PinnedMessages returns the chat's pinned messages, the latest pinned
	// first, at most PinsMax.
	PinnedMessages(chatID string) []*Message
	// AlbumMessage returns the ID of the first stored message of an album
	// (Message.Album), or "".
	AlbumMessage(chatID, albumID string) string
	// Open is called when the user opens a chat: mark it read, subscribe to presence.
	Open(chatID string)
	// ReportTyping reports composer activity. Empty chatID stops it; backends
	// expire activity after a short idle period and throttle network updates.
	ReportTyping(chatID string)
	// MarkRead marks chats read in the background ("Mark all as read").
	MarkRead(chatIDs []string)
	// Send queues a text message and returns it in its pending state.
	Send(chatID string, d Draft) *Message
	// Schedule sends a text message that WhatsApp shows the others at a
	// time from ScheduleMin to ScheduleMax from now, whether this app runs
	// then or not; shown is its text as typed. It goes in the background:
	// a ScheduledEvent says it's on the list, a NoticeEvent if it failed.
	Schedule(chatID string, d Draft, shown string, at time.Time) error
	// ScheduleFile schedules a file, with d's text as its caption, the
	// way Schedule does a text: it's uploaded now, and goes at at. A
	// photo is read before it returns, so its file may go then.
	ScheduleFile(chatID string, a Attachment, d Draft, shown string, at time.Time) error
	// Scheduled lists the messages scheduled in a chat ("" for every
	// chat), soonest first. Each joins its chat as a message of yours at
	// its time, with a MessageEvent and a ScheduledEvent.
	Scheduled(chatID string) []*Scheduled
	// Unschedule takes a scheduled message back before its time, without
	// the others knowing it was there, and reports whether it still was.
	// It may finish in the background: the message stays on the list
	// until then, and a NoticeEvent says how it went.
	Unschedule(chatID, id string) bool
	// SendWhisper sends a whisper's messages, in order, only to selected
	// group members. Its files are read before it returns (they may be
	// deleted then); it uploads and submits them in the background. The
	// buffered channel yields one error (nil on submission) and closes.
	// Submission does not confirm delivery. No ordinary outgoing message is
	// stored, broadcast, synced to self, or automatically retried.
	SendWhisper(w Whisper) <-chan error
	// PressButton answers a message's quick-reply button (Buttons[i]), or
	// with the row of its list button whose ID is row, and returns the
	// answer in its pending state, or nil.
	PressButton(m *Message, i int, row string) *Message
	// SendSticker sends a sticker that was received before, again, as a
	// reply to reply if it isn't nil.
	SendSticker(chatID string, sticker, reply *Message)
	// Stickers lists one of the sticker picker's sets, newest first.
	Stickers(set StickerSet) []*Message
	// OpenStickerPack loads the sticker pack m shares (m.Pack), from the
	// chat's zip or WhatsApp's sticker store, and hands it out in a
	// StickerPackEvent. Its stickers can be sent with SendSticker.
	OpenStickerPack(m *Message)
	// StickerPacks lists the packs added to the sticker picker, in their
	// order: as they were added, unless SetStickerPackOrder moved them.
	StickerPacks() []*StickerPack
	// SetStickerPackOrder puts the packs added to the picker in the order
	// of ids, all their IDs. A pack added later goes last.
	SetStickerPackOrder(ids []string)
	// PackStickers lists the stickers of a pack added to the picker.
	PackStickers(id string) []*Message
	// AddStickerPack adds a pack OpenStickerPack loaded to the picker, or
	// takes it off. WhatsApp doesn't sync packs between devices.
	AddStickerPack(id string, add bool)
	// FavoriteSticker reports whether a sticker message's file is one of
	// your favourite stickers.
	FavoriteSticker(m *Message) bool
	// SetFavoriteSticker adds a sticker message's file to your favourite
	// stickers, or removes it, and syncs that to your phone.
	SetFavoriteSticker(m *Message, fav bool)
	// Forward sends copies of messages to other chats.
	Forward(msgs []*Message, chatIDs []string)
	// React sets (or, with "", removes) your reaction to a message.
	React(m *Message, emoji string)
	// ReactSticker reacts to a message with a sticker (one received
	// before or from the picker, as SendSticker takes), besides the ones
	// you reacted with before: each person keeps StickerReactsMax, and
	// one more takes your oldest back.
	ReactSticker(m *Message, sticker *Message)
	// TakeBackSticker takes back your sticker reaction id to a message.
	TakeBackSticker(m *Message, id string)
	// Reactors lists who reacted to a message and with what: you first,
	// then the newest first.
	Reactors(m *Message) []Reactor
	// Delete deletes a message for you, or for everyone (your own messages).
	Delete(m *Message, forEveryone bool)
	// RequestAgain asks your phone again for a message still waiting
	// (KindWaiting), such as one that came while Restricted chat was on.
	// The phone's copy, if it sends one, replaces it.
	RequestAgain(m *Message)
	// DeleteGroupStatus revokes a group status (kept with the statuses, not
	// among chat messages), named by its group and ID; with group "" it
	// revokes one of your own status updates. A command's { delete }
	// routes here when its key names one rather than a stored message.
	DeleteGroupStatus(group, id string) error
	// Star stars or unstars a message.
	Star(m *Message, starred bool)
	// PinMessage pins a message to the top of its chat for d, for good
	// when d is PinForever, or unpins it when d is 0.
	PinMessage(m *Message, d time.Duration)
	// Replies lists the replies to an announcement, oldest first.
	Replies(m *Message) []Reply
	// SendReply replies to an announcement, and DeleteReply deletes a
	// reply for everyone (yours, or anyone's as an admin). A MessageEvent
	// for the announcement follows.
	SendReply(m *Message, text string)
	DeleteReply(m *Message, r Reply)
	// KeepInChat keeps a disappearing message in its chat for everyone, or
	// lets it disappear again (Unkeep).
	KeepInChat(m *Message, keep bool)
	// OpenedViewOnce marks a view once message opened on this computer.
	OpenedViewOnce(m *Message)
	// EditText returns the text of one of your messages to edit, with
	// each @mention as "@Name", and the mentions in it.
	EditText(m *Message) (string, []MentionRef)
	// Edit replaces the text or caption of one of your messages (see
	// CanEdit) with d's; d.Reply is ignored.
	Edit(m *Message, d Draft)
	// Versions returns the earlier texts of an edited message, oldest
	// first; m.Text is the newest.
	Versions(m *Message) []Version
	// Transcript returns what a voice message was transcribed to on this
	// computer, or nil.
	Transcript(chatID, id string) *Transcript
	// SetTranscript keeps a voice message's transcript. It can be called
	// from any goroutine.
	SetTranscript(chatID, id string, t Transcript)
	// Translation returns what a message was translated to on this
	// computer, or nil.
	Translation(chatID, id string) *Translation
	// SetTranslation keeps a message's translation. It can be called from
	// any goroutine.
	SetTranslation(chatID, id string, t Translation)
	// MessageInfo returns who got and read one of your messages, and
	// when. A ReceiptEvent for the message says it may have changed.
	MessageInfo(m *Message) *MessageInfo
	// SaveMedia saves messages' pictures or files (one, or an album's) to
	// the Downloads folder in the background; a NoticeEvent reports the
	// result.
	SaveMedia(ms ...*Message)
	// OpenMedia opens a video, voice message, audio file or document with
	// the system's app for it, downloading it first in the background; a
	// NoticeEvent reports failures.
	OpenMedia(m *Message)
	// MediaFile returns the path of a downloaded video, voice message,
	// audio file or document, or "" while it downloads in the background;
	// a MediaEvent announces the end.
	MediaFile(m *Message) string
	// StickerSound is MediaFile for the sound of a sticker (Message.Sound).
	StickerSound(m *Message) string
	// HasMediaFile reports whether MediaFile has the file already (or
	// MediaData, for a picture or sticker).
	HasMediaFile(m *Message) bool
	// Transfers lists the files uploading and downloading; TransferEvents
	// tell of every change.
	Transfers() []Transfer
	// CancelTransfer stops the upload or download of a message's file, if
	// one is going on. A message whose upload stops is removed: it never
	// went.
	CancelTransfer(chatID, msgID string)
	// SendFile sends a file, with the draft's text as its caption (and its
	// reply and mentions), and returns it in its pending state. The upload
	// runs in the background.
	SendFile(chatID string, a Attachment, d Draft) *Message
	// NewAlbum opens an album of photos and videos to send together: it
	// sends the message that announces them and returns its ID, for each
	// file's Attachment.Album, or "" when it can't.
	NewAlbum(chatID string, photos, videos int) string
	// SendContacts shares contacts (one-to-one chat IDs) as contact cards.
	SendContacts(chatID string, contactIDs []string) *Message
	// SendInteractive sends what the Interactive message builder wrote,
	// which must be Ready.
	SendInteractive(chatID string, d InteractiveDraft) *Message
	// SendPoll sends a poll.
	SendPoll(chatID string, p Poll) *Message
	// SendEvent sends an event. Answers to it come in, but can't be sent.
	SendEvent(chatID string, e NewEvent) *Message
	// VotePoll votes for options of a poll (indexes into Poll.Options),
	// in place of your earlier vote; none takes it back. A MessageEvent
	// with the new count follows.
	VotePoll(m *Message, options []int)
	// AddPollOption adds an option to a poll (yours, or one that lets
	// anyone add them). A MessageEvent follows.
	AddPollOption(m *Message, option string)
	// Votes lists who voted in a poll, or answered an event, newest
	// first.
	Votes(m *Message) []Vote
	// SendNewSticker sends a sticker made on this computer (a 512x512
	// WebP, animated or not), with a sound if sound isn't nil, as a reply
	// to reply if it isn't nil, and returns it in its pending state. The
	// upload runs in the background.
	SendNewSticker(chatID string, webp []byte, sound *StickerSound, reply *Message) *Message

	// Chat list actions. Each is followed by a ChatEvent (or ChatsEvent).
	SetArchived(chatID string, archived bool)
	// SetLocked moves a chat into Locked chats, or out of it.
	SetLocked(chatID string, locked bool)
	// ChatLock is the Chat lock's settings, synced from the phone.
	ChatLock() ChatLock
	// CheckLockCode reports whether code is the secret code that opens
	// Locked chats. It's slow (a key derivation): call it once per try.
	CheckLockCode(code string) bool
	// SetMuted mutes a chat for d, or for good when d is 0, or unmutes it.
	SetMuted(chatID string, muted bool, d time.Duration)
	// SetMuteAll turns a group's "Mute @all mentions" on or off.
	SetMuteAll(chatID string, on bool)
	SetPinned(chatID string, pinned bool)
	SetUnread(chatID string, unread bool)
	SetFavorite(chatID string, favorite bool)
	// Lists returns the custom chat lists.
	Lists() []*ChatList
	SetInList(chatID, listID string, in bool)
	// CreateList makes a custom list holding chats. A ListsEvent follows.
	CreateList(name string, chats []string)
	// ClearChat deletes a chat's messages; DeleteChat removes the chat too.
	// ClearChat empties a chat; keepStarred spares its starred messages.
	ClearChat(chatID string, keepStarred bool)
	DeleteChat(chatID string)
	// Contacts lists your saved contacts who are on WhatsApp, by name.
	Contacts() []*Contact
	// LookupPhone checks in the background whether a phone number (digits
	// with the country code) is on WhatsApp; a PhoneEvent answers.
	LookupPhone(phone string)
	// ResolveLink looks up the code of a channel, business message or
	// contact QR link in the background; a LinkEvent answers.
	ResolveLink(kind LinkKind, code string)
	// CreateGroup creates a group in the background; a GroupCreatedEvent
	// answers, after a ChatEvent for the new chat.
	CreateGroup(g NewGroup)
	// GroupInvite looks up the group of an invite link's code (the part
	// after https://chat.whatsapp.com/) in the background; an InviteEvent
	// answers.
	GroupInvite(code string)
	// JoinGroup joins the group of an invite link's code, or asks its
	// admins to let you in, in the background; a JoinedEvent answers.
	JoinGroup(code string)
	// LeaveGroup exits a group.
	LeaveGroup(chatID string)
	// ManageGroup changes a group you administer in the background. A
	// GroupEvent with the request's Ref answers, and an InfoEvent follows
	// when the group's details changed.
	ManageGroup(r GroupRequest)
	// SetBlocked blocks or unblocks a contact. An InfoEvent follows, and a
	// NoticeEvent on failure.
	SetBlocked(chatID string, blocked bool)
	// ExportChat writes a chat's messages sent from from up to to (either
	// zero for no bound) as text into the Downloads folder in the
	// background; a NoticeEvent reports the result.
	ExportChat(chatID string, from, to time.Time)
	// SetDisappearing sets a chat's disappearing messages timer (0 turns
	// it off) in the background. An InfoEvent follows, or a NoticeEvent
	// on failure.
	SetDisappearing(chatID string, d time.Duration)
	// SecurityCode works out the security code of a one-to-one chat in the
	// background; a SecurityCodeEvent answers.
	SecurityCode(chatID string)
	// Gallery looks up a page of media, documents, links or starred
	// messages in the background; a GalleryEvent answers. A new query
	// cancels the last one.
	Gallery(q GalleryQuery)
	// MediaSummary counts a chat's media, links and documents and finds
	// its newest pictures, for the info panel, in the background; a
	// MediaSummaryEvent answers. A new request cancels the last one.
	MediaSummary(chatID string)
	// MemberChanges lists who joined, left or changed role in a group
	// since this computer saw it, newest first.
	MemberChanges(chatID string) []MemberChange

	// SharedTheme returns the look someone set for everyone in a chat, or
	// nil; a ChatThemeEvent follows its changes. DropSharedTheme forgets it,
	// for the look the user chose since, or the default one.
	SharedTheme(chatID string) *SharedTheme
	DropSharedTheme(chatID string)
	// ShareTheme sets a chat's look for everyone in it, in the background.
	// A NoticeEvent says how it went.
	ShareTheme(chatID string, t SharedTheme)

	// Pref and SetPref keep small UI preferences (recent emoji).
	Pref(key string) string
	SetPref(key, value string)

	// Avatar returns the cached profile picture (JPEG) of a chat or user,
	// or nil. A missing or stale picture is fetched in the background and
	// announced with an AvatarEvent. Safe to call from any goroutine.
	Avatar(id string) []byte
	// AvatarKnown reports whether this computer has looked up the profile
	// picture of a chat or user, so that a nil Avatar means it has none
	// (as of that look) rather than that it isn't here yet. Safe to call
	// from any goroutine.
	AvatarKnown(id string) bool
	// ProfilePhoto downloads the full-size profile picture of a chat or
	// user (Avatar is a small preview) and returns it, or nil when there
	// is none or it can't be fetched. It blocks: call it off the UI
	// goroutine.
	ProfilePhoto(id string) []byte
	// MediaData returns a downloaded image or sticker, or nil. Missing media
	// is downloaded in the background and announced with a MediaEvent. Safe
	// to call from any goroutine.
	MediaData(chatID, msgID string) []byte
	// WantHD fetches the HD file of a picture showing in standard quality
	// (Message.HDOffered).
	WantHD(m *Message)
	// Info returns the contact or group details for the info panel. They
	// may be stale or nil; fresh ones are fetched in the background and
	// announced with an InfoEvent.
	Info(chatID string) *ChatInfo
	// Statuses lists the last 24 hours of status updates, own thread first.
	Statuses() []*StatusThread
	// ViewStatus marks a status update as seen.
	ViewStatus(threadID, statusID string)
	// LikeStatus likes someone's status update (the viewer's heart), or
	// takes the like back. Only its poster learns of it.
	LikeStatus(statusID string, like bool)
	// ReshareStatus shares someone else's status update (one with
	// StatusUpdate.Reshare set) to your own status, without naming its
	// poster, as phones' Reshare does. It posts like PostStatus.
	ReshareStatus(statusID string)
	// StatusViews returns who saw one of your own status updates and the
	// replies to it. A StatusEvent follows each new view or reply.
	StatusViews(statusID string) StatusViews
	// PostStatus posts a status update. It shows in your own thread at
	// once (a StatusEvent follows) while it uploads and sends in the
	// background; a NoticeEvent reports failure.
	PostStatus(p StatusPost)
	// StatusPrivacy returns who sees your status updates, or nil while it
	// isn't known yet: it is fetched in the background and announced with
	// a StatusEvent.
	StatusPrivacy() *StatusPrivacy
	// SetStatusPrivacy changes who sees your status updates and your own
	// audiences, and syncs them to your phone. p must be Editable.
	SetStatusPrivacy(p StatusPrivacy)
	// MuteStatus hides a contact's status updates (they're listed apart,
	// under Hidden) or shows them again, on your phone too.
	MuteStatus(id string, muted bool)
	// Channels lists followed channels, newest activity first.
	Channels() []*Channel
	// SuggestedChannels lists channels to follow.
	SuggestedChannels() []*Channel
	// FollowChannel follows a suggested channel; a ChannelsEvent follows.
	FollowChannel(id string)
	// UnfollowChannel stops following a channel; a ChannelsEvent follows.
	UnfollowChannel(id string)
	// MuteChannel mutes a channel's notifications, or unmutes them; a
	// ChannelsEvent follows.
	MuteChannel(id string, muted bool)
	// RefreshChannel fetches a channel's details (its description, link
	// and follower count) in the background; a ChannelsEvent follows.
	RefreshChannel(id string)
	// PostServerID is a channel post's server ID, which its link ends in,
	// or 0 when it isn't known.
	PostServerID(chat, id string) int
	// DiscoverChannels fetches more channels to follow than
	// SuggestedChannels lists at first; a ChannelsEvent follows.
	DiscoverChannels()
	// CreateChannel creates a channel of yours, with picture (a JPEG) when
	// it isn't nil, in the background; a ChannelCreatedEvent answers.
	CreateChannel(name, description string, picture []byte)
	// DeleteChannel deletes a channel you own, for everyone; a
	// ChannelsEvent follows, or a NoticeEvent on failure.
	DeleteChannel(id string)
	// Communities lists the user's communities.
	Communities() []*Community
	// Account returns your profile and settings as last fetched. Fresh
	// ones are fetched in the background, once a session and again when
	// they change, and announced with an AccountEvent.
	Account() *Account
	// SetProfileName and SetAbout change your name and about text,
	// SetProfilePhoto your picture (from a file; "" removes it). An
	// AccountEvent follows, or a NoticeEvent on failure.
	SetProfileName(name string)
	SetAbout(about string)
	SetProfilePhoto(path string)
	// SetPrivacy changes one of your privacy settings (a Privacy* key)
	// to one of its values (a Who* value).
	SetPrivacy(key, value string)
	// SetDefaultTimer sets the disappearing messages timer of new chats
	// (0 turns it off).
	SetDefaultTimer(d time.Duration)
	// Retry restarts pairing after the QR codes expired, or with new QR
	// codes while they are shown (after PrefHistorySync changed).
	Retry()
	// Logout unlinks this device and returns to the QR screen.
	Logout()
	Close()
}

// Backgrounder is implemented by backends that can run as an account
// that isn't open, beside the one in the window (the UI's background
// accounts).
type Backgrounder interface {
	// SetBackground says whether the account runs in the background. It
	// can be called before Start and at any time after. In the background
	// the account shows as unavailable, as WhatsApp does without a window
	// in front, so the phone still gets notifications; and once WhatsApp
	// logs it out, it reports StateQRExpired instead of linking again,
	// which only the window can show.
	SetBackground(on bool)
}

// PhonePairer is implemented by backends that can link with a phone
// number's pairing code instead of the QR code.
type PhonePairer interface {
	// PairPhone returns the code the phone of phone (international
	// format) enters to link this device, starting linking again if the QR
	// codes ran out. It blocks on the network, so it's called from any
	// goroutine but the UI's.
	PairPhone(phone string) (string, error)
}

// PrefKeeper is implemented by backends that wipe their data when the
// account logs out or the phone unlinks it.
type PrefKeeper interface {
	// KeepPrefs names the preferences that outlive the account's data:
	// the app's own (the theme, the zoom...), which the next account to
	// open takes over.
	KeepPrefs(keys []string)
}

// SearchKey is the form of a text that message search compares: case
// folded (so K matches k and the Kelvin sign, σ matches Σ and ς), Arabic
// diacritics/tatweel stripped and common Arabic letter variants normalized,
// without the formatting markers (*_~`) and mention marks that the chat
// doesn't show, so "*hello* world" is found by "hello world".
func SearchKey(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		switch r {
		case '*', '_', '~', '`', '\u2068', '\u2069', MentionNotifies, MentionAdmins, MentionGroup:
			continue
		}
		if IsArabicSearchIgnored(r) {
			continue
		}
		b.WriteRune(FoldRune(r))
	}
	return b.String()
}

// IsArabicSearchIgnored reports whether r is an Arabic diacritic or tatweel
// (kashida) ignored during search matching so queries without harakat match
// vocalized Arabic text.
func IsArabicSearchIgnored(r rune) bool {
	return (r >= 0x064B && r <= 0x065F) || r == 0x0670 || r == 0x0640
}

// FoldRune maps every rune of a case-folding orbit (K, k and the Kelvin
// sign) to the same one: its smallest, in lower case when that is an
// ASCII letter, and normalizes common Arabic letter variants (alef forms,
// alef maksura, teh marbuta) for search matching.
func FoldRune(r rune) rune {
	if r < 0x80 && r != 'k' && r != 'K' && r != 's' && r != 'S' {
		if 'A' <= r && r <= 'Z' {
			return r + 'a' - 'A'
		}
		return r
	}
	switch r {
	case 'أ', 'إ', 'آ', 'ٱ':
		return 'ا'
	case 'ى':
		return 'ي'
	case 'ة':
		return 'ه'
	}
	m := r
	for f := unicode.SimpleFold(r); f != r; f = unicode.SimpleFold(f) {
		m = min(m, f)
	}
	if 'A' <= m && m <= 'Z' {
		m += 'a' - 'A'
	}
	return m
}

// Account is your own profile, account details and privacy settings.
type Account struct {
	ID       string // your JID
	Phone    string // in international format, with a leading +
	LID      string
	Name     string
	About    string
	Username string
	// Linked is when this device was linked; zero when not known.
	Linked time.Time
	// Privacy maps Privacy* keys to Who* values. A key that's missing
	// isn't known yet.
	Privacy map[string]string
	// DefaultTimer is the disappearing messages timer of new chats, when
	// TimerKnown.
	DefaultTimer time.Duration
	TimerKnown   bool
	// Blocked lists blocked contacts, once BlockedKnown.
	Blocked      []Contact
	BlockedKnown bool
}

// Privacy settings, the keys of Account.Privacy.
const (
	PrivacyLastSeen     = "last"
	PrivacyOnline       = "online"
	PrivacyPhoto        = "profile"
	PrivacyAbout        = "status"
	PrivacyGroups       = "groupadd"
	PrivacyReadReceipts = "readreceipts"
	// PrivacyDefense is Block unknown account messages: "on_standard" or "off".
	PrivacyDefense = "defense"
)

// Who can see or do something, the values of Account.Privacy.
const (
	WhoEveryone       = "all"
	WhoContacts       = "contacts"
	WhoContactsExcept = "contact_blacklist"
	WhoNobody         = "none"
	WhoSameAsLastSeen = "match_last_seen" // PrivacyOnline only
)
