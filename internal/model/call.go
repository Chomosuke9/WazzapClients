package model

import "strconv"

// Call is a voice or video call, shown in its chat as a card in a bubble
// of its caller's, as on WhatsApp's phones: an icon in a circle, what came
// of it ("Missed voice call", "Silenced video call") and a line under it
// (how long it lasted, or why it rang unheard).
type Call struct {
	Video   bool
	Outcome CallOutcome
	// Secs is how long it lasted, 0 when it didn't connect or isn't known
	// (a call answered on the phone ends without this computer hearing).
	Secs int
	// Group is a group call, and Joined how many joined it (0 when it
	// isn't known).
	Group  bool
	Joined int
}

// CallOutcome is what came of a call.
type CallOutcome int

const (
	// CallMissed rang unanswered; one of yours wasn't answered.
	CallMissed CallOutcome = iota
	// CallAnswered connected.
	CallAnswered
	// CallSilenced rang silently while the phone was in Do Not Disturb.
	CallSilenced
	// CallSilencedUnknown rang silently: Silence unknown callers.
	CallSilencedUnknown
	// CallDeclined was turned down.
	CallDeclined
	// CallFailed couldn't connect.
	CallFailed
	// CallOngoing hasn't ended yet.
	CallOngoing
)

// Missed reports whether c is drawn in red: a call to you that wasn't
// answered.
func (c *Call) Missed(fromMe bool) bool {
	if fromMe {
		return false
	}
	switch c.Outcome {
	case CallMissed, CallSilenced, CallSilencedUnknown, CallDeclined:
		return true
	}
	return false
}

// Title is the card's first line: "Missed voice call", "Video call".
func (c *Call) Title(fromMe bool) string {
	kind := "voice call"
	if c.Video {
		kind = "video call"
	}
	if !fromMe {
		switch c.Outcome {
		case CallMissed:
			return "Missed " + kind
		case CallSilenced, CallSilencedUnknown:
			return "Silenced " + kind
		}
	}
	if c.Video {
		return "Video call"
	}
	return "Voice call"
}

// Detail is the card's second line: how long the call lasted (and, for
// a group call, how many joined), or else what came of it.
func (c *Call) Detail(fromMe bool) string {
	if c.Secs > 0 {
		s := CallLength(c.Secs)
		if c.Group && c.Joined > 0 {
			s += " · " + strconv.Itoa(c.Joined) + " joined"
		}
		return s
	}
	switch c.Outcome {
	case CallOngoing:
		return "Ongoing"
	case CallFailed:
		return "Couldn't connect"
	case CallAnswered:
		if fromMe {
			return ""
		}
		return "Answered on another device"
	}
	if fromMe {
		return "No answer"
	}
	switch c.Outcome {
	case CallSilenced:
		return "While in \"Do Not Disturb\""
	case CallSilencedUnknown:
		return "Unknown caller"
	case CallDeclined:
		return "Declined"
	}
	if c.Group {
		return "Group call"
	}
	return "Call back on your phone"
}

// CallLength words how long a call lasted as WhatsApp's phones do:
// "15 secs", "1 min", "1 hr 5 mins".
func CallLength(secs int) string {
	unit := func(n int, one string) string {
		if n == 1 {
			return "1 " + one
		}
		return strconv.Itoa(n) + " " + one + "s"
	}
	switch {
	case secs < 60:
		return unit(secs, "sec")
	case secs < 3600:
		return unit(secs/60, "min")
	}
	s := unit(secs/3600, "hr")
	if m := secs % 3600 / 60; m > 0 {
		s += " " + unit(m, "min")
	}
	return s
}
