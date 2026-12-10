package update

import (
	"os"
	"path/filepath"
	"strconv"
)

// ResumeEnv carries what the restarted gh-review should come back to.
const ResumeEnv = "GH_REVIEW_RESUME_PAGE"

// Restart replaces this process with the freshly installed gh-review, run
// with the same arguments, opening on page. It only returns on failure.
func Restart(page int) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if exe, err = filepath.EvalSymlinks(exe); err != nil {
		return err
	}
	env := append(os.Environ(), ResumeEnv+"="+strconv.Itoa(page))
	return reexec(exe, os.Args, env)
}

// ResumePage is the page a restart asked for, or -1, and forgets it so a
// later launch from this shell starts fresh.
func ResumePage() int {
	v, ok := os.LookupEnv(ResumeEnv)
	_ = os.Unsetenv(ResumeEnv)
	n, err := strconv.Atoi(v)
	if !ok || err != nil {
		return -1
	}
	return n
}
