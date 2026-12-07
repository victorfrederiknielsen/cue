# Stage guide: UX

The UX document says how a person uses the change: the journey, the screens, the
commands, and the words. It starts from the approved PRD.

## Sections

1. **Journeys**: one per user in the PRD. Each is numbered steps, from the first thing
   the user does to the result, with the failure paths.
2. **Commands**: each new or changed command, with its flags, its output, and its errors.
3. **Screens**: each TUI screen that changes, as an ASCII mock-up at 100x30 and at 80x24.
   Under each key mock-up, put `![<title>](screens/<k>.png)`, where `k` is the number of the
   screen, 1 to 3, in the last round's `round-<n>.ans` file. The gate renders that file to
   real images, and commits them next to the document. Link no other image. The mock-up
   stays as the text twin.
4. **Words**: the terms and messages that the user reads. One term per concept.
5. **Rules check**: how the design keeps the TUI council's rules in the README: one
   meaning per key, glyph, and colour; only valid keys in the key bar; the detail block
   at the bottom; no line wider than the screen.
6. **Prototype**: when the job builds one, what it shows, what it leaves out, and how to
   start it. The prototype is the main artifact: the mock-ups in section 3 describe the
   screens, and the prototype lets the reviewer try them.
7. **Open questions**: what the reviewer decides.

## Rules

- Every journey step traces to a PRD requirement.
- A mock-up shows real text, not "lorem ipsum".
- Show what the user sees when it goes wrong, not only when it works.
- At most 2,000 words. The limit counts prose. It does not count fenced blocks. A mock-up
  is a fenced block. The gate refuses a longer document. Show each screen once, at 80x24,
  and at 100x30 only when the layout changes between the two.
