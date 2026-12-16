package guard

// RefusedExample is a Bash form that the guard refuses under the policy of the dev-cue
// build job. The harness names these forms in the system prompt of every run.
type RefusedExample struct {
	Command string // example call, refused under the dev-cue build policy
	Name    string // how the system prompt names the form
	Needs   string // first word of the command; "" when no policy allows it
}

// RefusedExamples lists the Bash forms that a run often tries and the guard refuses.
// A form with a Needs command is refused only while that command is not in policy.commands.
var RefusedExamples = []RefusedExample{
	{Command: "GOOS=linux go vet ./...", Name: "variable assignments before a command (`GOOS=linux go vet`)"},
	{Command: "echo $?", Name: "`$?`"},
	{Command: "ls $HOME", Name: "`$VAR`"},
	{Command: `grep -rn "a$b" .`, Name: "`$VAR` inside a quoted pattern"},
	{Command: "ls $(pwd)", Name: "`$(...)`"},
	{Command: "ls `pwd`", Name: "backticks"},
	{Command: "cat <<EOF\nx\nEOF", Name: "heredocs"},
	{Command: "cat <<< x", Name: "here-strings"},
	{Command: "ls internal/*.go", Name: "unquoted `*`, `?`, `[`, and `{a,b}` (name each file, or quote the pattern of a grep)"},
	{Command: "find . -name x", Name: "`find`", Needs: "find"},
	{Command: "git -C ../other log", Name: "`git -C`"},
	{Command: "sed -n 1,5p f", Name: "`sed`", Needs: "sed"},
}
