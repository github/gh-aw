package nodejs

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

//go:embed permission_flag.cjs
var permissionFlagScript []byte

var permissionFlagCache sync.Map // map[string]string

// Permissions configures the Node.js permission model for a Program.
type Permissions struct {
	FSRead       []string // directories or files the program may read
	ChildProcess bool
}

// Program describes a standalone Node.js process running a JavaScript file.
type Program struct {
	File             string       // path of a JavaScript file; never source text
	Args             []string     // process.argv[2:]
	Permissions      *Permissions // nil: no permission model
	StrictRejections bool         // --unhandled-rejections=strict
	CheckOnly        bool         // --check: parse without running
	Executable       string       // default: Executable()
}

// Command builds an *exec.Cmd that runs p.File with Node.js.
func (p Program) Command(ctx context.Context) (*exec.Cmd, error) {
	if p.File == "" || strings.HasPrefix(p.File, "-") {
		return nil, errors.New("nodejs: program file must be a path to a JavaScript file")
	}
	nodePath := p.Executable
	if nodePath == "" {
		var err error
		nodePath, err = Executable()
		if err != nil {
			return nil, err
		}
	}

	var args []string
	if p.Permissions != nil {
		flag, err := permissionFlag(ctx, nodePath)
		if err != nil {
			return nil, err
		}
		args = append(args, flag)
		for _, readPath := range p.Permissions.FSRead {
			args = append(args, "--allow-fs-read="+readPath)
		}
		if !fileWithinReadPaths(p.File, p.Permissions.FSRead) {
			args = append(args, "--allow-fs-read="+p.File)
		}
		if p.Permissions.ChildProcess {
			args = append(args, "--allow-child-process")
		}
	}
	if p.StrictRejections {
		args = append(args, "--unhandled-rejections=strict")
	}
	if p.CheckOnly {
		args = append(args, "--check")
	}
	args = append(args, p.File)
	args = append(args, p.Args...)

	return exec.CommandContext(ctx, nodePath, args...), nil
}

// Command builds an *exec.Cmd that runs file with args under Node.js.
func Command(ctx context.Context, file string, args ...string) (*exec.Cmd, error) {
	return Program{File: file, Args: args}.Command(ctx)
}

func fileWithinReadPaths(file string, readPaths []string) bool {
	cleanFile := filepath.Clean(file)
	for _, root := range readPaths {
		cleanRoot := filepath.Clean(root)
		if cleanFile == cleanRoot {
			return true
		}
		prefix := cleanRoot
		if !strings.HasSuffix(prefix, string(filepath.Separator)) {
			prefix += string(filepath.Separator)
		}
		if strings.HasPrefix(cleanFile, prefix) {
			return true
		}
	}
	return false
}

func permissionFlag(ctx context.Context, nodePath string) (string, error) {
	if cached, ok := permissionFlagCache.Load(nodePath); ok {
		if flag, ok := cached.(string); ok {
			return flag, nil
		}
	}

	probeFile, err := os.CreateTemp("", "gh-aw-nodejs-perm-*.cjs")
	if err != nil {
		return "", fmt.Errorf("failed to detect Node.js permission support: %w", err)
	}
	probePath := probeFile.Name()
	defer os.Remove(probePath)

	if _, err := probeFile.Write(permissionFlagScript); err != nil {
		_ = probeFile.Close()
		return "", fmt.Errorf("failed to detect Node.js permission support: %w", err)
	}
	if err := probeFile.Close(); err != nil {
		return "", fmt.Errorf("failed to detect Node.js permission support: %w", err)
	}

	probeCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(probeCtx, nodePath, probePath)
	cmd.Env = []string{}
	output, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("failed to detect Node.js permission support: %w", err)
	}

	flag := strings.TrimSpace(string(output))
	if flag != "--permission" && flag != "--experimental-permission" {
		return "", ErrPermissionsUnsupported
	}
	permissionFlagCache.Store(nodePath, flag)
	return flag, nil
}
