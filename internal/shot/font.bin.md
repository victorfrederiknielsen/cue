# font.bin

`font.bin` is the bitmap atlas of Go Mono and Go Mono Bold (BSD-3). A person generates it
and commits it next to this file. Until then, `Render` refuses every screen that has a
character from the atlas, with the rule `font`.

To generate it, run this in `internal/shot/gen`:

```sh
go mod tidy
go run . -out ../font.bin
```

Commit `font.bin`, and the `go.mod` and `go.sum` that `go mod tidy` writes in `gen/`. They
pin the version of `golang.org/x/image` that the atlas comes from.

`go run . -check -out ../font.bin` fails when the file differs from what the generator
makes. `test/ci.sh` runs it. The generator prints a line for each character that Go Mono
lacks; `TestTUIRunesHaveGlyphs` fails for such a character that the TUI uses. After a
change to `font.bin`, update the golden hashes:

```sh
UPDATE_GOLDEN=1 go test ./internal/shot
```

The package embeds `font.b*`, so this note keeps the package building without `font.bin`.
