package ui

import "github.com/chomosuke9/wazzapclients/internal/ui/icon"

// Material Symbols Rounded standing in for WhatsApp's glyphs. Status and
// Channels have no close equivalent and are drawn by hand in draw.go.
var (
	icChats         = icon.Chat
	icChatsFill     = icon.ChatFill
	icCall          = icon.Call
	icGroups        = icon.Groups
	icGroupsFill    = icon.GroupsFill
	icArchive       = icon.Archive
	icMedia         = icon.PhotoLibrary
	icNewChat       = icon.AddCommentFill
	icMenu          = icon.MoreVert
	icSearch        = icon.Search
	icVideo         = icon.Videocam
	icDropDown      = icon.ArrowDropDown
	icAttach        = icon.AttachFile
	icEmoji         = icon.SentimentSatisfied
	icMic           = icon.Mic
	icSend          = icon.SendFill
	icMuted         = icon.NotificationsOff
	icPin           = icon.Keep
	icTick          = icon.Check
	icTicks         = icon.DoneAll
	icClock         = icon.Schedule
	icFailed        = icon.Error
	icImage         = icon.Image
	icLock          = icon.LockFill
	icBack          = icon.ArrowBack
	icRefresh       = icon.Refresh
	icDoodles       = icon.Brush
	icBlock         = icon.Block
	icGroup         = icon.GroupFill
	icPerson        = icon.PersonFill
	icChevron       = icon.KeyboardArrowDown
	icChevronTwice  = icon.KeyboardDoubleArrowDown
	icDocument      = icon.Description
	icLocation      = icon.LocationOn
	icSticker       = icon.StickyNote2
	icStickerSmiley = icon.StickerSmiley
	icContact       = icon.Person
	icHeadphones    = icon.Headphones

	// The attach menu and file bubbles.
	icDocumentFill   = icon.DescriptionFill
	icPhotosFill     = icon.PhotoLibraryFill
	icHeadphonesFill = icon.HeadphonesFill
	icCameraFill     = icon.PhotoCameraFill
	icCamera         = icon.PhotoCamera
	icExplore        = icon.GridView
	icEventFill      = icon.EventFill
	icStickerFill    = icon.StickyNote2Fill
	icLogout         = icon.Logout
	icSwitchAccount  = icon.SwitchAccount
	icBubble         = icon.ChatBubble

	icGroupsLine    = icon.Groups
	icAddCircle     = icon.AddCircle
	icAdd           = icon.Add
	icClose         = icon.Close
	icAddPhoto      = icon.AddAPhoto
	icEdit          = icon.Edit
	icCallLine      = icon.Call
	icVideoLine     = icon.Videocam
	icVideoOff      = icon.VideocamOff
	icMicOff        = icon.MicOff
	icCallEnd       = icon.CallEnd
	icCallFill      = icon.CallFill
	icVideoFill     = icon.VideocamFill
	icMicFill       = icon.MicFill
	icPersonAdd     = icon.PersonAdd
	icPersonAddFill = icon.PersonAddFill
	icPermMedia     = icon.PermMedia
	icStar          = icon.Star
	icPalette       = icon.Palette
	icPhotoLibrary  = icon.PhotoLibrary
	icWallpaper     = icon.Image
	icLockOutline   = icon.Lock
	icShield        = icon.Security
	icAdminBadge    = icon.ShieldPersonFill
	icSettings      = icon.Settings
	icGroupAdd      = icon.GroupAdd
	icLink          = icon.Link
	icMail          = icon.Mail
	icList          = icon.FormatListBulleted
	icHeart         = icon.Favorite
	icHeartFill     = icon.FavoriteFill
	icAddToList     = icon.SwitchAccount
	icClear         = icon.DoNotDisturbOn
	icThumbDown     = icon.ThumbDown
	icThumbUp       = icon.ThumbUp // a group's reactions (info panel)
	icChevronRight  = icon.ChevronRight
	icDelete        = icon.Delete
	icDragHandle    = icon.DragHandle
	icLaptop        = icon.LaptopWindows
	icAccount       = icon.AccountCircle
	icKey           = icon.Key
	icBell          = icon.Notifications
	icKeyboard      = icon.Keyboard
	icHelp          = icon.Help
	icVerified      = icon.VerifiedFill
	icCampaign      = icon.CampaignFill
	icInfo          = icon.Info
	icPublic        = icon.Public
	icTranslate     = icon.Translate
	icLiveHelp      = icon.LiveHelp
	icSort          = icon.Sort

	// Chat and message menus.
	icBellLine      = icon.Notifications
	icMarkUnread    = icon.MarkChatUnread
	icCancel        = icon.Cancel
	icSubmenu       = icon.ArrowRight
	icReply         = icon.Reply
	icReplyPrivate  = icon.ThreeP
	icCopy          = icon.ContentCopy
	icOffer         = icon.Sell // an offer's card
	icOpenInNew     = icon.OpenInNew
	icUnsupported   = icon.DisabledByDefaultFill
	icForward       = icon.Forward
	icForwardOne    = icon.Reply.Mirrored() // "Forwarded"; the double arrow says "many times"
	icNext          = icon.ArrowBack.Mirrored()
	icCheckBox      = icon.CheckBox
	icCheckBoxEmpty = icon.CheckBoxOutlineBlank
	icStarFill      = icon.StarFill
	icTrending      = icon.TrendingUp
	icPinFill       = icon.KeepFill
	icReact         = icon.Mood // a hovered message's React button
	icDownload      = icon.Download
	icKeep          = icon.Bookmark     // Keep in chat
	icKept          = icon.BookmarkFill // a kept message's meta
	icZoomIn        = icon.ZoomIn
	icZoomOut       = icon.ZoomOut
	icChevronLeft   = icon.ChevronLeft
	icPlayFill      = icon.PlayArrowFill
	icPauseFill     = icon.PauseFill
	icVolumeFill    = icon.VolumeUpFill
	icVolumeOffFill = icon.VolumeOffFill
	icVolume        = icon.VolumeUp
	icSoundBars     = icon.SoundBars
	icDiamond       = icon.Diamond // the sticker picker's premium button
	icDiamondFill   = icon.DiamondFill
	icVolumeOff     = icon.VolumeOff
	icZap           = icon.BoltFill  // a Zap's badge (viewonce.go)
	icMusic         = icon.MusicNote // a status's song (status.go)
	icStorage       = icon.DataUsage

	// Settings > Performance.
	icSpeed  = icon.Speed
	icTune   = icon.Tune
	icMemory = icon.Memory

	// Extra features and slash commands.
	icExtension       = icon.Extension
	icExtensionGray   = icon.ExtensionQuestion
	icTerminal        = icon.Terminal
	icPersonRemove    = icon.PersonRemove
	icAddModerator    = icon.AddModerator
	icRemoveModerator = icon.RemoveModerator
	icEditNote        = icon.EditNote
	icLockOpen        = icon.LockOpen
	icCasino          = icon.Casino
	icCalculate       = icon.Calculate
	icDeleteSweep     = icon.DeleteSweep
	icBackspace       = icon.Backspace
	icScheduleSend    = icon.ScheduleSend
	icSchedule        = icon.Schedule
	icBedtime         = icon.Bedtime
	icVisibilityOff   = icon.VisibilityOff
	icVisibility      = icon.Visibility
	icVisibilityFill  = icon.VisibilityFill
	icPersonCheck     = icon.HowToReg

	// Emoji picker categories.
	icEmojiPeople  = icon.Mood
	icEmojiNature  = icon.Pets
	icEmojiFood    = icon.LocalCafe
	icEmojiSport   = icon.SportsBasketball
	icEmojiTravel  = icon.DirectionsCar
	icEmojiObjects = icon.Lightbulb
	icEmojiSymbols = icon.EmojiSymbols
	icEmojiFlags   = icon.Flag

	// The info panel's pages.
	icShare       = icon.Share
	icRepeat      = icon.Repeat // a status update's Reshare
	icRobot       = icon.SmartToy
	icFork        = icon.Fork // the flow editor's If / Otherwise
	icDevices     = icon.Devices
	icGroupAdmins = icon.ManageAccounts
)
