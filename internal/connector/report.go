package connector

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

// reportTool is a code-analysis tool that leaves report files in a project.
type reportTool struct {
	kind    string
	summary string // what describe says
	dir     string // the tool's output folder in the project
	files   []string
	title   string // the source's title, before the project folder's name
	missing string // what to do when the output isn't there
}

// reportTools has one entry per source kind the report connector serves (ADR 0011).
var reportTools = []reportTool{{
	kind:    "graphify",
	summary: "A project Graphify has analyzed: its folder, as an absolute path or one starting with ~/",
	dir:     "graphify-out",
	files:   []string{"GRAPH_REPORT.md"},
	title:   "Graphify report",
	missing: "run graphify in the project first",
}}

// report is the built-in connector for a tool's reports. Its target is the project's
// folder. It copies the tool's report files and never runs the tool.
type report struct{ tool reportTool }

func (r report) Describe() (Description, error) {
	return Description{Protocol: Protocol, SourceKind: r.tool.kind, Summary: r.tool.summary}, nil
}

// ApprovalText is the paths of the files that would be copied.
func (r report) ApprovalText(target string) (string, error) {
	project, err := localPath(target)
	if err != nil {
		return "", err
	}
	var paths []string
	for _, f := range r.tool.files {
		paths = append(paths, filepath.Join(project, r.tool.dir, f))
	}
	return strings.Join(paths, ", "), nil
}

func (r report) Preview(req Request) (Preview, error) {
	project, _, err := r.read(req.Target)
	if err != nil {
		return Preview{}, err
	}
	title := r.tool.title + " " + filepath.Base(project)
	return Preview{Title: strings.Trim(title, " ./"), Files: r.tool.files}, nil
}

func (r report) Pull(req Request) (Pull, error) {
	_, contents, err := r.read(req.Target)
	if err != nil {
		return Pull{}, err
	}
	for i, b := range contents {
		if err := os.WriteFile(filepath.Join(req.Dir, r.tool.files[i]), b, 0o644); err != nil {
			return Pull{}, err
		}
	}
	return Pull{Complete: true, PullRecord: noRecord}, nil
}

// read returns the expanded project folder and each report's content. It refuses a
// symlinked output folder or report, which could redirect an approved copy.
func (r report) read(target string) (project string, contents [][]byte, err error) {
	if project, err = localPath(target); err != nil {
		return "", nil, err
	}
	// real returns an error unless path is there and is what the mode says, not a link to it.
	real := func(path string, mode fs.FileMode) error {
		info, err := os.Lstat(path)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			return fmt.Errorf("%s doesn't exist: %s", path, r.tool.missing)
		case err != nil:
			return err
		case info.Mode().Type() != mode:
			kind := "file"
			if mode == fs.ModeDir {
				kind = "folder"
			}
			return fmt.Errorf("%s isn't a real %s: loremd doesn't follow symlinks here", path, kind)
		}
		return nil
	}
	dir := filepath.Join(project, r.tool.dir)
	if err := real(dir, fs.ModeDir); err != nil {
		return "", nil, err
	}
	for _, f := range r.tool.files {
		path := filepath.Join(dir, f)
		if err := real(path, 0); err != nil {
			return "", nil, err
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return "", nil, err
		}
		if !utf8.Valid(b) {
			return "", nil, fmt.Errorf("%s isn't UTF-8 text", path)
		}
		contents = append(contents, b)
	}
	return project, contents, nil
}
