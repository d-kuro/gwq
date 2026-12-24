package worktree

import (
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/bmatcuk/doublestar/v4"
	"github.com/d-kuro/gwq/internal/filesystem"
)

// CopyFilesWithGlob copies files from srcRoot to dstRoot, supporting glob patterns and preserving directory structure.
// A pattern that matches a directory copies it recursively. Git metadata, and dstRoot itself when it lies within
// srcRoot, are never copied. Symlinked files are copied as regular files; symlinked directories are followed only
// when a pattern names them literally. Each file is copied at most once.
// Nothing is written outside dstRoot, even when the branch checked out there has symlinks that lead out of it.
// The returned errors cover failed copies and skipped symlinks; copying continues for all files.
func CopyFilesWithGlob(fs filesystem.FileSystemInterface, srcRoot, dstRoot string, patterns []string) []error {
	dst, err := os.OpenRoot(dstRoot)
	if err != nil {
		return []error{fmt.Errorf("open destination: %w", err)}
	}
	defer func() { _ = dst.Close() }()

	c := &fileCopier{
		fs:      fs,
		dst:     dst,
		srcRoot: srcRoot,
		dstRoot: dstRoot,
		dstDirs: map[string]bool{},
		copied:  map[string]bool{},
		skipped: map[string]error{},
	}
	if info, err := fs.Stat(dstRoot); err == nil {
		c.dstInfo = info
	}
	for _, pattern := range patterns {
		c.copyPattern(pattern)
	}
	for _, relPath := range c.skipOrder {
		if !c.copied[relPath] {
			c.errs = append(c.errs, c.skipped[relPath])
		}
	}
	return c.errs
}

// fileCopier holds the state of a single CopyFilesWithGlob call. Relative
// paths are slash-separated and relative to srcRoot and dstRoot.
type fileCopier struct {
	fs        filesystem.FileSystemInterface
	dst       *os.Root // dstRoot, for writes that must not leave it
	srcRoot   string
	dstRoot   string
	dstInfo   os.FileInfo      // dstRoot, which may lie within srcRoot, e.g. basedir = "./worktrees"
	dstDirs   map[string]bool  // whether a source directory is dstRoot, by relative path
	copied    map[string]bool  // relative paths already copied
	skipped   map[string]error // skipped symlinks, reported unless a later pattern copies them
	skipOrder []string
	errs      []error
}

// copyPattern processes a single glob pattern and copies matching files and directories.
func (c *fileCopier) copyPattern(pattern string) {
	// WithNoFollow keeps ** out of symlinked directories and reports wildcard
	// matches that are symlinks as such.
	err := doublestar.GlobWalk(os.DirFS(c.srcRoot), pattern, func(relPath string, d os.DirEntry) error {
		c.copyEntry(relPath, d)
		return nil
	}, doublestar.WithNoFollow())
	if err != nil {
		c.errs = append(c.errs, fmt.Errorf("invalid glob pattern %q: %w", pattern, err))
	}
}

// copyEntry copies a file, or a directory recursively, unless it was already
// copied or must never be copied.
func (c *fileCopier) copyEntry(relPath string, d os.DirEntry) {
	if c.copied[relPath] || isGitMetadata(relPath) || c.inDestination(relPath, d.IsDir()) {
		return
	}

	srcPath := filepath.Join(c.srcRoot, relPath)
	if d.Type()&os.ModeSymlink != 0 {
		info, err := c.fs.Stat(srcPath)
		if err != nil {
			c.skip(relPath, fmt.Errorf("skip broken symlink %q: %w", srcPath, err))
			return
		}
		if info.IsDir() {
			c.skip(relPath, fmt.Errorf("skip symlinked directory %q", srcPath))
			return
		}
	}
	c.copied[relPath] = true

	// Both paths can resolve to the same file, e.g. through a symlink checked
	// out in both worktrees. Writing to it would empty the source.
	if c.isShared(relPath) {
		return
	}
	if d.IsDir() {
		c.copyDirectory(relPath, srcPath)
		return
	}
	if err := c.copySingleFile(relPath, srcPath); err != nil {
		c.errs = append(c.errs, err)
	}
}

// isShared reports whether relPath is the same file or directory in srcRoot
// and dstRoot.
func (c *fileCopier) isShared(relPath string) bool {
	srcInfo, err := c.fs.Stat(filepath.Join(c.srcRoot, relPath))
	if err != nil {
		return false
	}
	dstInfo, err := c.fs.Stat(filepath.Join(c.dstRoot, relPath))
	return err == nil && os.SameFile(srcInfo, dstInfo)
}

// copyDirectory recursively copies a directory and its contents.
func (c *fileCopier) copyDirectory(relPath, srcPath string) {
	entries, err := c.fs.ReadDir(srcPath)
	if err != nil {
		c.errs = append(c.errs, fmt.Errorf("read directory %q: %w", srcPath, err))
		return
	}
	if err := c.dst.MkdirAll(relPath, 0755); err != nil {
		c.errs = append(c.errs, fmt.Errorf("create directory for %q: %w", srcPath, err))
		return
	}
	for _, entry := range entries {
		c.copyEntry(path.Join(relPath, entry.Name()), entry)
	}
}

// skip records a skipped symlink. It is not marked as copied, so a pattern
// naming it literally still follows it, and is reported once at the end.
func (c *fileCopier) skip(relPath string, err error) {
	if _, ok := c.skipped[relPath]; !ok {
		c.skipped[relPath] = err
		c.skipOrder = append(c.skipOrder, relPath)
	}
}

// inDestination reports whether relPath is dstRoot or lies under it.
// Directories are compared by identity, so dstRoot is recognized through
// symlinks and case variants too.
func (c *fileCopier) inDestination(relPath string, isDir bool) bool {
	dir := relPath
	if !isDir {
		dir = path.Dir(relPath)
	}
	for ; dir != "."; dir = path.Dir(dir) {
		isDst, ok := c.dstDirs[dir]
		if !ok {
			info, err := c.fs.Stat(filepath.Join(c.srcRoot, dir))
			isDst = err == nil && os.SameFile(info, c.dstInfo)
			c.dstDirs[dir] = isDst
		}
		if isDst {
			return true
		}
	}
	return false
}

// copySingleFile copies the file at srcPath to relPath, creating parent directories as needed.
func (c *fileCopier) copySingleFile(relPath, srcPath string) (retErr error) {
	if err := c.dst.MkdirAll(path.Dir(relPath), 0755); err != nil {
		return fmt.Errorf("create directory for %q: %w", srcPath, err)
	}

	srcFile, err := c.fs.Open(srcPath)
	if err != nil {
		return fmt.Errorf("open source file %q: %w", srcPath, err)
	}
	defer func() {
		if closeErr := srcFile.Close(); closeErr != nil && retErr == nil {
			retErr = fmt.Errorf("close source file %q: %w", srcPath, closeErr)
		}
	}()

	srcInfo, err := srcFile.Stat()
	if err != nil {
		return fmt.Errorf("stat source file %q: %w", srcPath, err)
	}
	dstFile, err := c.dst.OpenFile(relPath, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, srcInfo.Mode().Perm())
	if err != nil {
		return fmt.Errorf("copy %q: %w", srcPath, err)
	}
	defer func() {
		if closeErr := dstFile.Close(); closeErr != nil && retErr == nil {
			retErr = fmt.Errorf("copy %q: %w", srcPath, closeErr)
		}
	}()

	if _, err := io.Copy(dstFile, srcFile); err != nil {
		return fmt.Errorf("copy %q: %w", srcPath, err)
	}

	return nil
}

// isGitMetadata reports whether a slash-separated relative path has a .git
// element. Copying it would clobber the new worktree's own .git file. The
// comparison ignores case for case-insensitive filesystems.
func isGitMetadata(relPath string) bool {
	return slices.ContainsFunc(strings.Split(relPath, "/"), func(elem string) bool {
		return strings.EqualFold(elem, ".git")
	})
}
