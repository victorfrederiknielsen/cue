Changes made after round 1:

- **Widths.** The run table counts the column of the selection bar, so COST and the header fit at every width. Fixes Theo 1.
- **The dock.** A reason is red with ✗ only when the run failed; otherwise it is dim, without the glyph. On the Job screen the dock leaves out the job name. Fixes Ines 1 and Theo 3.
- **A filter belongs to its screen.** Opening a run saves the list's filter and clears it. esc in the run goes straight back, and the list gets its filter back. Fixes Mara 1.
- **LAST RUN on the Jobs tab.** Each job row shows its newest run: the glyph and the age (`✗ 26s ago`). It goes before TODAY and is the first column to give way when the screen is narrow. Fixes Mara 3.
- **The tab line** starts at the same left edge as the column header, with no trailing space. Fixes Theo 4.
- **The sample data.** The fixture's extra runs come from gate items with real titles, so "manual run" no longer hides the real case. Fixes Mara 2.
