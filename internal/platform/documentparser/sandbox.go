package documentparser

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"syscall"
	"time"
	"unicode/utf8"
)

// Bound process count across services in the current gateway process.
var workers = make(chan struct{}, 2)

// Parse only launches a packaged Linux helper with no network, no gateway
// environment and no access to application storage or credentials.
func Parse(ctx context.Context, mime string, data []byte) ([]Section, error) {
	if mime != PDF && mime != DOCX && mime != XLSX {
		return nil, ErrInvalid
	}
	if len(data) == 0 {
		return nil, ErrInvalid
	}
	if len(data) > maxInputBytes {
		return nil, ErrLimit
	}
	if runtime.GOOS != "linux" {
		return nil, ErrUnavailable
	}
	select {
	case workers <- struct{}{}:
		defer func() { <-workers }()
	case <-ctx.Done():
		return nil, ctx.Err()
	default:
		return nil, ErrUnavailable
	}
	helper := os.Getenv("HR_DOCUMENT_PARSER_BIN")
	if helper == "" {
		helper = "/usr/local/bin/hr-document-parser"
	}
	if !filepath.IsAbs(helper) || !executable(helper) || !executable("/usr/bin/bwrap") || !executable("/usr/bin/prlimit") || (mime == PDF && !executable("/usr/bin/pdftotext")) {
		return nil, ErrUnavailable
	}
	args := []string{"--as=2147483648", "--cpu=5", "--fsize=0", "--nofile=64", "--core=0", "--", "/usr/bin/bwrap",
		"--unshare-all", "--die-with-parent", "--new-session", "--cap-drop", "ALL", "--clearenv",
		"--setenv", "LANG", "C", "--setenv", "HOME", "/", "--setenv", "GOMEMLIMIT", "64MiB", "--setenv", "GOMAXPROCS", "2",
		"--dev", "/dev", "--dir", "/tmp", "--ro-bind", helper, "/hr-document-parser"}
	if mime == PDF {
		args = append(args, "--ro-bind", "/usr/bin/pdftotext", "/usr/bin/pdftotext")
		for _, dir := range []string{"/lib", "/lib64", "/usr/lib", "/usr/lib64", "/usr/share/fonts", "/usr/share/poppler", "/etc/fonts"} {
			args = append(args, "--ro-bind-try", dir, dir)
		}
	}
	args = append(args, "--remount-ro", "/", "--chdir", "/", "--", "/hr-document-parser", mime)
	return run(ctx, data, exec.CommandContext, "/usr/bin/prlimit", args...)
}

func executable(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular() && info.Mode().Perm()&0111 != 0
}

func run(ctx context.Context, data []byte, command func(context.Context, string, ...string) *exec.Cmd, program string, args ...string) ([]Section, error) {
	job, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	cmd := command(job, program, args...)
	cmd.Env = []string{"LANG=C"}
	cmd.Stdin = bytes.NewReader(data)
	cmd.WaitDelay = time.Second
	var stdout cappedBuffer
	stdout.limit = 6*maxOutputBytes + 16*1024 // JSON escaping overhead.
	cmd.Stdout = &stdout
	err := cmd.Run()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if stdout.exceeded || errors.Is(job.Err(), context.DeadlineExceeded) {
		return nil, ErrLimit
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		if status, ok := exit.Sys().(syscall.WaitStatus); ok && status.Signal() == syscall.SIGXCPU {
			return nil, ErrLimit
		}
		switch exit.ExitCode() {
		case 20:
			return nil, ErrInvalid
		case 21:
			return nil, ErrLimit
		}
	}
	if err != nil {
		return nil, ErrUnavailable
	}
	var sections []Section
	if !utf8.Valid(stdout.Bytes()) || json.Unmarshal(stdout.Bytes(), &sections) != nil || len(sections) > maxPages {
		return nil, ErrInvalid
	}
	total := 0
	for _, section := range sections {
		total += len(section.Text)
		if total > maxOutputBytes || section.Page > maxPages {
			return nil, ErrLimit
		}
	}
	return sections, nil
}
