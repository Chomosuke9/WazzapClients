package model

import (
	"image"
	"time"
)

// PrefCamera is the Pref key of the camera calls use: its name, or "" for
// the system's first.
const PrefCamera = "device_camera"

// CallState is where a voice or video call is.
type CallState int

const (
	// CallRinging is someone calling you: answer it or decline.
	CallRinging CallState = iota
	// CallCalling is your call going out, until the other side answers.
	CallCalling
	// CallConnecting is an answered call whose sound isn't flowing yet.
	CallConnecting
	// CallActive is a call you're in.
	CallActive
	// CallEnded is a call that is over; LiveCall.Err may say why.
	CallEnded
)

// CallPerson is someone else in a call.
type CallPerson struct {
	// ID is their one-to-one chat's.
	ID string
	// Ringing is someone who was called and hasn't answered yet.
	Ringing bool
	// Muted is their microphone off (known in a call with one person
	// only), and Video their camera on.
	Muted, Video bool
}

// LiveCall is the voice or video call there is, with one person or, in a
// group call, several. There is one at a time: while it lasts, another
// incoming call is declined as busy.
type LiveCall struct {
	ID string
	// ChatID is the chat called: a person's, or a group's for a call you
	// started there. A group call that comes in names who started it.
	ChatID string
	// Group is a call of several people.
	Group bool
	// People are the others in the call: the one person, or a group
	// call's, those still ringing too.
	People []CallPerson
	// Incoming is a call someone else started.
	Incoming bool
	// Video is a call that started as a video call.
	Video bool
	State CallState
	// Since is when the call connected (zero before).
	Since time.Time
	// Muted is your microphone turned off, and Camera your camera on.
	Muted, Camera bool
	// Err says why an ended call ended, when that is worth telling.
	Err string
}

// CallEvent brings the call's new state.
type CallEvent struct{ Call LiveCall }

// CallBackend is voice and video calls. One call exists at a time, so
// the methods act on the call the last CallEvent told of.
type CallBackend interface {
	// StartCall calls a person, or every member of a group (WhatsApp
	// takes 32 people in a call), with or without video. A CallEvent
	// follows, or a NoticeEvent when it can't.
	StartCall(chatID string, video bool)
	// AnswerCall answers the call that is ringing.
	AnswerCall()
	// EndCall declines the ringing call, or hangs up.
	EndCall()
	// SetCallMuted turns your microphone off or on in the call.
	SetCallMuted(muted bool)
	// SetCallCamera turns your camera on or off in the call.
	SetCallCamera(on bool)
	// SetCallCameraSource chooses the camera calls use, by its name ("" is
	// the system's first): it sets PrefCamera and, while your camera is on
	// in a call, goes on with the new one.
	SetCallCameraSource(name string)
	// CallFrame returns the newest picture of the video of someone in
	// the call (a CallPerson's ID), or with "" of your camera, and a
	// number that changes with the picture; nil when there is none. The
	// picture isn't written to again. Safe to call from any goroutine.
	CallFrame(who string) (*image.RGBA, uint64)
}
