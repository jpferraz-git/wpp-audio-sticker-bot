# Active Recall Quiz Protocol (NotebookLM Style)

> **Purpose:** Lock in idiomatic Go and architectural concepts after every Socratic Alignment Phase and doubt-clearing session.

## When to Trigger
Immediately after:
1. All **Mandatory Socratic Questions** for a Phase/Milestone have been answered and validated; AND
2. All follow-up **user doubts** from that phase have been clarified and documented in `/home/joao/Documentos/obsidian-notes/Study/Projects/WhatsApp Audio Sticker Bot/`.

## Quiz Format
- **Length:** 4 to 6 targeted questions per phase.
- **Mix:**
  - **Multiple-choice scenario questions** (4 options A–D, real production trade-offs, no trivial textbook definitions).
  - **1–2 "Spot the Bug / Architecture Trap" questions** grounded in the phase's Go pitfalls (e.g., `%v` vs `%w`, goroutine leaks, concurrent map writes, missing `CommandContext`).
- **Interactive Loop:**
  1. Present all questions numbered so the user can reply concisely (`1-B, 2-A...`).
  2. Grade each answer explaining **why the right option wins** and **why the tempting distractor fails in production**.
  3. Append a brief note of any missed concept back into the corresponding Obsidian note.
