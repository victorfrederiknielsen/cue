# ci-fix skill: the part that reads the item data

<!-- S1: ideas.md says the skill gets "a typed document". I guess it is still $CUE_INPUT,
     with a schema next to it. I do not know its name, so I repeat the fields by hand. -->
<!-- S2: the schema has types but no descriptions (t.string() has no .describe()), so this
     table is still the only place that says what a field means. -->

You run inside cue. The items are in the JSON file `$CUE_INPUT`. Each item has a `data`
object from the CI gate:

| Field | Meaning |
|---|---|
| `repo` | the repository, `owner/name` |
| `run_id`, `url` | the failed GitHub Actions run on `main` |
| `workflow` | the workflow name |
| `head_sha` | the commit that the run tested |
| `log` | the file with the logs of the failed jobs. It can be missing (see step 2) |

<!-- S3: no prep_error field is declared. How does a skill learn that prepare failed?
     I guess the item never reaches the skill, or `log` is missing. -->
<!-- S4: does a `gone` item still reach the skill with `gone: true`, as in listen-review? -->

## Steps for each item

1. If `gone` is true, run `cue report done <ref>`. A later run passed.
2. If `log` is missing, run `cue report failed <ref> "no failed log"`.
3. Run `cue report started <ref>`.
4. Read `log` with the Read tool. Do not run `gh run view`; the gate did that.
5. Find the first failing step and its error. ...
