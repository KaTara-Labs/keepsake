# Made-up chat logs in other date and time styles (v0.23.0)

Every name here is invented. These logs test the parser's new shapes
(internal/parser/dates.go) and the index's date reading (internal/index/dates.go):

- `ivy_marchetti`: day first, 24-hour. `Bramble Oakes.txt` settles the order itself
  (14/12/2026), `Fennel Drake.txt` has only dates like 03/04/2026 and is settled by
  the folder, `chat-2026-04-03.txt` by its file name.
- `otto_quillfeather`: month first, 12-hour with "p.m.", "a.m." and "pm", two-digit
  years, 12 AM and 12 PM. `Juniper Ash.txt` is settled by time order alone.
- `pia_lindqvist`: only dates like 03/04/2026 that nothing settles: Keepsake keeps
  them without a date until the region or the user's answer says.
- `quinn_harrow`: time only, 24-hour and 12-hour in one folder, dots between hour and
  minute, and `Odd Style.txt`, a style Keepsake does not know (kept as written, counted).
