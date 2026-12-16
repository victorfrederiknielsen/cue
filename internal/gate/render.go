package gate

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/victorfrederiknielsen/cue/internal/gate/kit"
	"github.com/victorfrederiknielsen/cue/internal/harness"
	"github.com/victorfrederiknielsen/cue/internal/job"
	"github.com/victorfrederiknielsen/cue/internal/store"
)

// The limits of one render. A breach fails the render. Tests change them.
var (
	RenderLimit = 10 * time.Second
	MaxRender   = 1 << 20
)

// SourceSuffix ends the name of a job source.
const SourceSuffix = ".job.ts"

// moduleLine starts each stderr line in which the kit names a module that the render loaded.
const moduleLine = "cue-render-module "

// ErrNoPermission means this Node has no permission model flag.
var ErrNoPermission = errors.New("this node has no permission model (--permission); use node 22.13 or later, or pass --trust-source for a source that you trust")

// RenderOptions are the options of a render.
type RenderOptions struct {
	// TrustSource renders with no permission grant: the source can read, write, and run
	// what the user can. Use it only for a source that you trust.
	TrustSource bool
	// Replace lets WriteJobFile replace a job file that has no render header: a job file
	// that a person wrote.
	Replace bool
}

// ErrHandWritten means that the job file beside a job source has no render header, so a
// person wrote it, and a render does not replace it.
var ErrHandWritten = errors.New("has no render header, so a person wrote it")

// Rendered is the result of the two runs of a render.
type Rendered struct {
	JSON    []byte   // the default export of the job source, as one line of JSON
	Modules []string // the files that the import loaded, absolute and sorted
	Flag    string   // the permission flag that the render used; "" with TrustSource
}

var permissionFlags sync.Map // node path -> flag

// PermissionFlag returns the flag that turns on the permission model of the node at path:
// --permission, or --experimental-permission on an older node. It reads `node --help`.
func PermissionFlag(node string, env []string) (string, error) {
	if f, ok := permissionFlags.Load(node); ok {
		return f.(string), nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, node, "--help")
	cmd.Env = harness.CleanEnv(env)
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("render: node --help failed: %v", err)
	}
	flag, err := flagFromHelp(string(out))
	if err != nil {
		return "", err
	}
	permissionFlags.Store(node, flag)
	return flag, nil
}

// flagFromHelp picks the permission flag that a node's --help text lists.
func flagFromHelp(help string) (string, error) {
	for _, f := range []string{"--permission", "--experimental-permission"} {
		for _, line := range strings.Split(help, "\n") {
			fields := strings.Fields(line)
			if len(fields) > 0 && strings.TrimRight(fields[0], ",") == f {
				return f, nil
			}
		}
	}
	return "", ErrNoPermission
}

// capWriter keeps up to n bytes and calls stop when more come.
type capWriter struct {
	buf  bytes.Buffer
	n    int
	over bool
	stop func()
}

func (c *capWriter) Write(p []byte) (int, error) {
	if c.buf.Len()+len(p) > c.n {
		c.over = true
		c.buf.Write(p[:max(0, c.n-c.buf.Len())])
		c.stop()
		return len(p), nil
	}
	return c.buf.Write(p)
}

// Render runs the job source at src twice under the Node permission model and returns
// its default export as JSON. It runs the kit's run.ts, which the binary embeds. A source
// that prints another line on the second run fails the render.
func Render(ctx context.Context, src string, env []string, opts RenderOptions) (*Rendered, error) {
	node, _, err := FindNode(env)
	if err != nil {
		return nil, err
	}
	flag := ""
	if !opts.TrustSource {
		if flag, err = PermissionFlag(node, env); err != nil {
			return nil, err
		}
	}
	src, err = filepath.Abs(src)
	if err != nil {
		return nil, err
	}
	dir, err := filepath.EvalSymlinks(filepath.Dir(src))
	if err != nil {
		return nil, err
	}
	src = filepath.Join(dir, filepath.Base(src))
	kitDir, err := os.MkdirTemp("", "cue-render-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(kitDir)
	if kitDir, err = filepath.EvalSymlinks(kitDir); err != nil {
		return nil, err
	}
	for name, b := range kit.Files() {
		if err := os.WriteFile(filepath.Join(kitDir, name), b, 0o644); err != nil {
			return nil, err
		}
	}
	realNode, err := filepath.EvalSymlinks(node)
	if err != nil {
		realNode = node
	}
	var args []string
	if flag != "" {
		args = append(args, flag, "--allow-fs-read="+dir, "--allow-fs-read="+kitDir)
		if g := nodeGrant(realNode); g != "" {
			args = append(args, "--allow-fs-read="+g)
		}
	}
	args = append(args, "--disable-warning=ExperimentalWarning", filepath.Join(kitDir, "run.ts"), src, "--render")

	var first, second *renderRun
	for pass := 0; pass < 2; pass++ {
		r, err := renderOnce(ctx, node, args, dir, kitDir, env, pass)
		if err != nil {
			return nil, err
		}
		if pass == 0 {
			first = r
		} else {
			second = r
		}
	}
	if !bytes.Equal(first.json, second.json) || !slices.Equal(first.modules, second.modules) {
		return nil, errors.New("render: two renders of the source gave different output; the source must not depend on the clock, random numbers, or the environment")
	}
	return &Rendered{JSON: first.json, Modules: first.modules, Flag: flag}, nil
}

func byteSize(n int) string {
	if n >= 1<<20 && n%(1<<20) == 0 {
		return fmt.Sprintf("%d MiB", n>>20)
	}
	return fmt.Sprintf("%d bytes", n)
}

// nodeGrant returns the folder of the Node install that a render may read: the parent of
// the folder that holds the node binary. It returns "" when that folder is the root or the
// home folder, which hold far more than Node.
func nodeGrant(realNode string) string {
	bin := filepath.Dir(realNode)
	if filepath.Base(bin) != "bin" {
		return ""
	}
	prefix := filepath.Dir(bin)
	home, _ := os.UserHomeDir()
	if home != "" {
		if h, err := filepath.EvalSymlinks(home); err == nil {
			home = h
		}
	}
	if prefix == string(filepath.Separator) || prefix == "." || prefix == home {
		return ""
	}
	return prefix
}

type renderRun struct {
	json    []byte
	modules []string
}

// renderEnv is the environment of a render: CleanEnv without the variables that hold a
// model key or a model setting, and without HOME, USER, and LOGNAME, which passEnv sets. A
// source can copy any variable that it sees into the rendered file, which is then committed.
func renderEnv(base []string) []string {
	var out []string
	for _, kv := range harness.CleanEnv(base) {
		k, _, _ := strings.Cut(kv, "=")
		if strings.HasPrefix(k, "ANTHROPIC_") || strings.HasPrefix(k, "CLAUDE_") || k == "HOME" || k == "USER" || k == "LOGNAME" {
			continue
		}
		out = append(out, kv)
	}
	return out
}

// passEnv gives each render pass its own HOME, USER, and LOGNAME, so a source that reads
// them prints another line on the next pass. HOME is a folder in kitDir that does not
// exist. Pass 1 also sets CI, which pass 0 leaves out.
func passEnv(kitDir string, pass int) []string {
	n := strconv.Itoa(pass)
	env := []string{"HOME=" + filepath.Join(kitDir, "home-"+n), "USER=cue-render-" + n, "LOGNAME=cue-render-" + n}
	if pass > 0 {
		env = append(env, "CI=1")
	}
	return env
}

// renderOnce runs node once. The environment is renderEnv and passEnv, so the source sees
// no secret. pass gives the kit its clock and seed. kitDir is the folder of the kit, whose
// stack frames a failure leaves out.
func renderOnce(ctx context.Context, node string, args []string, dir, kitDir string, env []string, pass int) (*renderRun, error) {
	ctx, cancel := context.WithTimeout(ctx, RenderLimit)
	defer cancel()
	cmd := exec.CommandContext(ctx, node, args...)
	cmd.Dir = dir
	cmd.Env = append(renderEnv(env), "CUE_RENDER_PASS="+strconv.Itoa(pass))
	cmd.Env = append(cmd.Env, passEnv(kitDir, pass)...)
	out := &capWriter{n: MaxRender, stop: cancel}
	errw := &capWriter{n: 256 << 10, stop: cancel}
	cmd.Stdout, cmd.Stderr = out, errw
	runErr := runGroup(cmd)
	var mods []string
	var diag []string
	for _, l := range strings.Split(errw.buf.String(), "\n") {
		if p, ok := strings.CutPrefix(l, moduleLine); ok {
			mods = append(mods, p)
		} else if strings.TrimSpace(l) != "" {
			diag = append(diag, l)
		}
	}
	switch {
	case out.over:
		return nil, fmt.Errorf("render: the output is larger than %s", byteSize(MaxRender))
	case errw.over:
		return nil, errors.New("render: the source wrote too much to stderr")
	case ctx.Err() != nil && errors.Is(ctx.Err(), context.DeadlineExceeded):
		return nil, fmt.Errorf("render timed out after %s", RenderLimit)
	case runErr != nil:
		return nil, fmt.Errorf("render failed: %v%s", runErr, tailNote(renderDiag(diag, kitDir)))
	}
	text := bytes.TrimSpace(out.buf.Bytes())
	if !json.Valid(text) || len(text) == 0 || text[0] != '{' {
		return nil, errors.New("render: the source printed no JSON object")
	}
	sort.Strings(mods)
	return &renderRun{json: text, modules: slices.Compact(mods)}, nil
}

// maxDiag is the most lines of a failed render that the error keeps.
const maxDiag = 20

// nodeCodeRe matches the code line of the object that Node prints after the stack of an error.
var nodeCodeRe = regexp.MustCompile(`^code: '[A-Z0-9_]+'$`)

// renderDiag returns the stderr lines of a failed render that help to fix the source: the
// file and line of the failure, the code under it, the error, and each stack frame in a file
// of the user. It leaves out the frames of Node itself and of the kit, the error's code
// object, and the Node version line, and keeps the first maxDiag lines.
func renderDiag(lines []string, kitDir string) string {
	var out []string
	codeObj := false // the lines are in the code object that follows the stack
	nodeLoc := 0     // the lines left of a code excerpt in Node itself
	for _, l := range lines {
		t := strings.TrimSpace(l)
		switch {
		case strings.HasPrefix(t, "node:"):
			// A location in Node itself, such as the line that throws an uncaught error. The
			// code line and the caret line follow it.
			nodeLoc = 2
			continue
		case nodeLoc > 0:
			nodeLoc--
			if strings.Trim(t, "^") == "" {
				nodeLoc = 0
			}
			continue
		case strings.HasPrefix(t, "at ") && (strings.Contains(t, "node:") || kitDir != "" && strings.Contains(t, kitDir)):
			continue
		case strings.HasPrefix(t, "Node.js v"):
			continue
		case nodeCodeRe.MatchString(t):
			codeObj = true
			continue
		case codeObj && t == "}":
			codeObj = false
			continue
		}
		out = append(out, l)
	}
	if len(out) > maxDiag {
		out = append(out[:maxDiag], fmt.Sprintf("(%d more lines)", len(out)-maxDiag))
	}
	return store.Clean(strings.Join(out, "\n"))
}

// RenderedFile is the result of RenderJobFile.
type RenderedFile struct {
	Content []byte       // the text of the job file: the header, then the JSON
	Modules []string     // the files that the import loaded, absolute and sorted
	Sources []job.Source // the files of the header, the source first
}

// RenderFile renders the job source at src into the text of its job file: the header, then
// the JSON. It checks the JSON as job.LoadFile does, and it writes nothing.
func RenderFile(ctx context.Context, src string, env []string, opts RenderOptions) ([]byte, error) {
	f, err := RenderJobFile(ctx, src, env, opts)
	if err != nil {
		return nil, err
	}
	return f.Content, nil
}

// RenderJobFile is RenderFile with the modules that the render loaded and the files of the
// header. It writes nothing.
func RenderJobFile(ctx context.Context, src string, env []string, opts RenderOptions) (*RenderedFile, error) {
	if !strings.HasSuffix(src, SourceSuffix) {
		return nil, fmt.Errorf("a job source ends in %s", SourceSuffix)
	}
	r, err := Render(ctx, src, env, opts)
	if err != nil {
		return nil, err
	}
	abs, _ := filepath.Abs(src)
	dir, err := filepath.EvalSymlinks(filepath.Dir(abs))
	if err != nil {
		return nil, err
	}
	base := filepath.Base(abs)
	name := strings.TrimSuffix(base, SourceSuffix)

	// Check the JSON with the decode and the checks of LoadFile.
	var pretty bytes.Buffer
	if err := json.Indent(&pretty, r.JSON, "", "  "); err != nil {
		return nil, err
	}
	pretty.WriteByte('\n')
	tmp, err := os.CreateTemp(dir, "."+name+".render-*.tmp")
	if err != nil {
		return nil, err
	}
	defer os.Remove(tmp.Name())
	_, werr := tmp.Write(pretty.Bytes())
	if cerr := tmp.Close(); werr == nil {
		werr = cerr
	}
	if werr != nil {
		return nil, werr
	}
	j, err := job.LoadFile(tmp.Name())
	if err != nil {
		return nil, fmt.Errorf("render: %s", strings.TrimPrefix(err.Error(), filepath.Base(tmp.Name())+": "))
	}

	// The header lists the source, each module that the import loaded, and the gate file.
	files := map[string]bool{filepath.Join(dir, base): true}
	for _, m := range r.Modules {
		files[m] = true
	}
	for p := range files {
		if !within(dir, p) {
			return nil, fmt.Errorf("render: %s is outside the jobs folder", p)
		}
	}
	if j.Gate != nil && j.Gate.File != "" {
		g := GateFile(j)
		if !filepath.IsAbs(g) {
			g = filepath.Join(dir, g)
		}
		if real, err := filepath.EvalSymlinks(g); err == nil {
			files[real] = true
		}
	}
	list := make([]string, 0, len(files))
	for p := range files {
		list = append(list, p)
	}
	sort.Strings(list)
	var sources []job.Source
	add := func(p string) error {
		sum, err := job.HashFile(p)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		sources = append(sources, job.Source{Path: filepath.ToSlash(rel), Sum: sum})
		return nil
	}
	if err := add(filepath.Join(dir, base)); err != nil {
		return nil, err
	}
	for _, p := range list {
		if p == filepath.Join(dir, base) {
			continue
		}
		if err := add(p); err != nil {
			return nil, err
		}
	}
	return &RenderedFile{
		Content: append([]byte(job.Header(sources)), pretty.Bytes()...),
		Modules: r.Modules,
		Sources: sources,
	}, nil
}

// within reports whether p is dir or a path below it. Both are absolute and have no symlink.
func within(dir, p string) bool {
	rel, err := filepath.Rel(dir, p)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

// checkRendered checks that the job file at dest is missing, or holds the header that a render
// writes. It returns ErrHandWritten for a job file without one.
func checkRendered(dest string) error {
	f, err := os.Open(dest)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer f.Close()
	head := make([]byte, 64<<10)
	n, _ := io.ReadFull(f, head)
	if len(job.ParseHeader(head[:n])) == 0 {
		return fmt.Errorf("%s %w; move it away, or pass --replace to replace it", dest, ErrHandWritten)
	}
	return nil
}

// JobFileOf returns the path of the job file that a render of the job source writes.
func JobFileOf(src string) string { return strings.TrimSuffix(src, SourceSuffix) + ".yaml" }

// WriteJobFile renders src and writes the job file beside it. It writes a temp file and
// renames it, so a failed render leaves the old job file. A job file with no render header
// stops it before the render, unless opts.Replace is set. It returns the job file's path.
func WriteJobFile(ctx context.Context, src string, env []string, opts RenderOptions) (string, error) {
	dest := JobFileOf(src)
	if !opts.Replace {
		if err := checkRendered(dest); err != nil {
			return "", err
		}
	}
	content, err := RenderFile(ctx, src, env, opts)
	if err != nil {
		return "", err
	}
	tmp, err := os.CreateTemp(filepath.Dir(dest), "."+filepath.Base(dest)+".tmp-*")
	if err != nil {
		return "", err
	}
	_, werr := tmp.Write(content)
	if cerr := tmp.Close(); werr == nil {
		werr = cerr
	}
	if werr == nil {
		werr = os.Chmod(tmp.Name(), 0o644)
	}
	if werr == nil {
		werr = os.Rename(tmp.Name(), dest)
	}
	if werr != nil {
		os.Remove(tmp.Name())
		return "", werr
	}
	return dest, nil
}
