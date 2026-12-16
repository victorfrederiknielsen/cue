# Functions for the scripts that keep a sample daemon in a fixed folder under /tmp, such as
# test/demo.sh and test/council-fixture.sh. Source this file; it works in bash and in zsh.
# A script whose folder need not be fixed uses mktemp -d instead.

# sample_folder <folder>: fails when the folder is a symlink or another user owns it. Run
# it before the script reads, writes, or removes anything in the folder.
sample_folder() {
  if [ -L "$1" ] || { [ -e "$1" ] && [ ! -O "$1" ]; }; then
    echo "$1 is a symlink or another user owns it; remove it, or set E to another folder" >&2
    return 1
  fi
}

# stop_sample <folder>: stops the process whose pid is in <folder>/daemon.pid, but only
# when that process is a cue daemon. Any other pid in the file is left alone.
stop_sample() {
  [ -f "$1/daemon.pid" ] || return 0
  _sample_pid=$(cat "$1/daemon.pid")
  case $_sample_pid in '' | *[!0-9]*) return 0 ;; esac
  case $(ps -p "$_sample_pid" -o args= 2>/dev/null) in
    *cue\ daemon) kill "$_sample_pid" 2>/dev/null; sleep 0.5 ;;
  esac
  return 0
}
