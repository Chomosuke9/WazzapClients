# Drawing a flow

A flow is a bot you draw: blocks for what happens, and wires for what comes next. It needs no code. This page is
for making one in the app's editor. To write one as a file, by hand or with an AI, see
[Writing a flow as a file](flows.md).

![The flow editor: blocks on a canvas, the list of them on the left, and the chat to try the flow in on the right](screenshots/flow.png)

## Your first flow

This one answers `.menu` with buttons.

1. Open **Settings > Extra features > Bot builder** and press **New flow**. It opens with an example to change.
   Press **Start from empty**.
2. Drag **Message** from the list on the left onto the canvas. On the right, under **When a message**,
   pick **Is a command** and write `.menu`. Under **Who writes it**, pick **Everyone**, so that you can use it too.
3. Drag **Send buttons** beside it. Write "What would you like?", and name two buttons, `Order` and `Opening hours`.
4. Pull a wire from the dot on the right of Message to Send buttons.
5. Send buttons has a dot for each button. Pull a wire from the one for `Opening hours` and let go where the canvas is
   empty: a menu asks which block goes there. Pick **Send message** and write "Every day, 9 to 5."
6. Do the same from `Order`, with **Ask and wait**: "How many?" Under **Keep the answer as**, write `cups`. From its **Answered** goes a last
   **Send message**: "{cups} cups, on their way!"
7. Open **Try it**, on the right, and press Enter. Press the buttons as someone would. The block it's at lights up.
8. Name the flow, press **Save**, and turn on the switch beside it.

A block that still needs something has a mark. With no block selected, the right side lists what's left to do.

## Getting around

| To | |
| --- | --- |
| Add a block | Drag it from the list, or click it there to add it after the selected one |
| Put one between two others | Drag it onto the wire between them |
| Connect | Pull a wire from a dot to a block. Let go of it over nothing, or press the **+** of a dot without a wire, to pick a new block |
| Take a wire away | Click it, then its ✕ or Delete |
| Move around | Drag the canvas, or scroll. Ctrl and the wheel zooms; **Fit** shows all of it |
| Make it neat | **Tidy up** lays out the whole flow from left to right |
| Undo | Ctrl+Z, and Ctrl+Shift+Z or Ctrl+Y to do it again |
| By keyboard | Enter fills in the selected block, the arrows move it, Delete takes it out |

## Which block to use

| You want it to | Use |
| --- | --- |
| Start with a word, a command or any message | **Message** |
| Start by itself, every morning | **At a time** |
| Greet who joins a group | **Someone joins** |
| Let people choose | **Send buttons**, for a few choices. **Interactive message**, for lists, cards and more |
| Ask something and use the answer | **Ask and wait**: name the answer, then write `{its_name}` in a later block |
| Ask several things at once | **Interactive message**, a **Form**: each answer has a name, shown beside its question |
| Take only a number, or an email | **Ask and wait** too: it asks again when the answer doesn't fit |
| Do one thing or another | **If / Otherwise**, or **Choose a way** when there are more than two |
| Answer otherwise at night | **Check the time** |
| Count, or remember something | **Set a value**. It keeps it for this time, or for good: for each person, each chat or the whole bot |
| Do something several times | **Repeat**, with a wire from the last block back to it |
| Surprise | **Pick at random** for ways on, **Set a value** for a text or number |
| Look something up | **Get from the web** |
| Anything else | **Run JavaScript** |

## Shapes that come back

Most flows are made of these.

- **A line.** Message → Send message → React. Each block has one wire out, so to do two things, put one after the other.
- **A menu.** Message → Send buttons → a block for each button. For a menu that comes back, lead the last block of each way
  to the buttons again.
- **A form.** Ask and wait → Ask and wait → Send message, each question with a name of its own. The last one has them all:
  "Thanks {first}! {cups} cups to {address}."
- **A check.** If / Otherwise right after the start. Yes goes on, and Otherwise says what's missing: "Write a city after it, like
  .weather London."
- **A loop.** Repeat → Ask and wait → If / Otherwise, and from Otherwise back to Repeat. Its **Done** is where the tries are used up.
- **A counter.** Set a value, adding 1 and kept for good → If / Otherwise, more than 9 → Send message.

[Recipes](flows.md#recipes) has whole flows of these shapes, and [Flows to import](bots.md#flows-to-import) some that are ready to use.

## Trying it

**Try it** is a chat with someone made up. It follows the wires, says what each block did, and shows what a message looks
like. Try what people do wrong too: an answer that isn't a number, a word no button has, no answer at all (**Don't answer**).

Nothing is sent to WhatsApp, but code runs and web addresses are opened for real. Someone joining, leaving or
reacting, and the times of day, are buttons under the chat.

## When it doesn't do what you meant

| What happens | Why |
| --- | --- |
| It doesn't answer you | Under **Who writes it**, a Message block has **Others** until you pick **Everyone** |
| It doesn't answer anyone | Its switch is off, or **Run bots** is. The app has to run too, with its window open or closed |
| It's saved, but won't turn on | A block still needs something. Click the canvas, and the right side says which |
| It stops halfway | A dot on the way has no wire. That's fine where the talk is over |
| A message has a gap where `{something}` was | No block on the way taken gave that value. Names are lowercase, without spaces |
| It does only the first of two things | A dot has one wire. Put the second block after the first |
| It answers in every group | Under **Where**, a Message block has **Every chat** until you pick others |

With nothing selected, the right side shows what a saved flow did lately, errors and their lines too.

## Sharing it

**Export** saves the flow as a `.flow.json` file, to keep or give to someone, who opens it with **Import flows**. Chats, files
and snippets chosen in it stay out of the file. All that's written in its blocks is in it: look for keys and phone numbers
before you share it. [Flows as files](bots.md#flows-as-files) has the details.
