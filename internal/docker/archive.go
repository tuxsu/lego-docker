package docker

import (
	"archive/tar"
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"path"
	"sort"
	"strings"

	"github.com/containerd/errdefs"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"
)

const maxFileSize = 16 << 20

func validatePath(filename string) error {
	if filename == "/" || !path.IsAbs(filename) || path.Clean(filename) != filename || strings.ContainsAny(filename, "\\\x00") {
		return fmt.Errorf("invalid absolute container file path %q", filename)
	}
	return nil
}

func pathChain(filename string) []string {
	result := []string{"/"}
	current := ""
	for _, component := range strings.Split(strings.TrimPrefix(filename, "/"), "/") {
		current += "/" + component
		result = append(result, current)
	}
	return result
}

func validateStat(stat container.PathStat, directory bool) error {
	if stat.Mode&os.ModeSymlink != 0 || stat.LinkTarget != "" {
		return fmt.Errorf("symbolic link is not allowed")
	}
	if directory && !stat.Mode.IsDir() {
		return fmt.Errorf("ancestor is not a directory")
	}
	if !directory && !stat.Mode.IsRegular() {
		return fmt.Errorf("target is not a regular file")
	}
	return nil
}

func (c *Client) inspectPaths(ctx context.Context, id, filename string, allowMissing bool, seen map[string]bool) error {
	for _, current := range pathChain(filename) {
		if _, exists := seen[current]; exists {
			continue
		}
		result, err := c.api.ContainerStatPath(ctx, id, client.ContainerStatPathOptions{Path: current})
		if errdefs.IsNotFound(err) && allowMissing && current != "/" {
			seen[current] = false
			continue
		}
		if err != nil {
			return fmt.Errorf("stat container %s path %s: %w", id, current, err)
		}
		if err := validateStat(result.Stat, current != filename); err != nil {
			return fmt.Errorf("container path %s: %w", current, err)
		}
		seen[current] = true
	}
	return nil
}

func (c *Client) Put(ctx context.Context, id string, files []File) error {
	paths := make(map[string]bool, len(files))
	for _, file := range files {
		if err := validatePath(file.Path); err != nil {
			return err
		}
		if file.Mode < 0 || file.Mode&^0777 != 0 || file.UID < 0 || file.GID < 0 || len(file.Data) > maxFileSize {
			return fmt.Errorf("invalid mode, ownership, or size for %s", file.Path)
		}
		if paths[file.Path] {
			return fmt.Errorf("duplicate container path %s", file.Path)
		}
		paths[file.Path] = true
	}
	for filename := range paths {
		for parent := path.Dir(filename); parent != "/"; parent = path.Dir(parent) {
			if paths[parent] {
				return fmt.Errorf("file %s is an ancestor of %s", parent, filename)
			}
		}
	}
	if len(files) == 0 {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, c.apiTimeout)
	defer cancel()
	seen := make(map[string]bool)
	directories := make(map[string]File)
	for _, file := range files {
		if err := c.inspectPaths(ctx, id, file.Path, true, seen); err != nil {
			return err
		}
		for _, parent := range pathChain(path.Dir(file.Path)) {
			if parent == "/" || seen[parent] {
				continue
			}
			if _, exists := directories[parent]; !exists {
				directories[parent] = file
			}
		}
	}
	archive, err := buildTar(files, directories)
	if err != nil {
		return err
	}
	_, err = c.api.CopyToContainer(ctx, id, client.CopyToContainerOptions{DestinationPath: "/", Content: bytes.NewReader(archive)})
	if err != nil {
		return fmt.Errorf("copy files to container %s: %w", id, err)
	}
	return nil
}

func buildTar(files []File, directories map[string]File) ([]byte, error) {
	var buffer bytes.Buffer
	writer := tar.NewWriter(&buffer)
	names := make([]string, 0, len(directories))
	for filename := range directories {
		names = append(names, filename)
	}
	sort.Strings(names)
	for _, filename := range names {
		owner := directories[filename]
		if err := writer.WriteHeader(&tar.Header{Name: strings.TrimPrefix(filename, "/") + "/", Typeflag: tar.TypeDir, Mode: 0755, Uid: owner.UID, Gid: owner.GID}); err != nil {
			return nil, fmt.Errorf("write directory tar header: %w", err)
		}
	}
	for _, file := range files {
		if err := writer.WriteHeader(&tar.Header{
			Name: strings.TrimPrefix(file.Path, "/"), Typeflag: tar.TypeReg,
			Mode: file.Mode, Uid: file.UID, Gid: file.GID, Size: int64(len(file.Data)),
		}); err != nil {
			return nil, fmt.Errorf("write file tar header: %w", err)
		}
		if _, err := writer.Write(file.Data); err != nil {
			return nil, fmt.Errorf("write tar data: %w", err)
		}
	}
	if err := writer.Close(); err != nil {
		return nil, fmt.Errorf("close tar: %w", err)
	}
	return buffer.Bytes(), nil
}

func (c *Client) Read(ctx context.Context, id, filename string) ([]byte, error) {
	if err := validatePath(filename); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, c.apiTimeout)
	defer cancel()
	if err := c.inspectPaths(ctx, id, filename, false, make(map[string]bool)); err != nil {
		return nil, err
	}
	copied, err := c.api.CopyFromContainer(ctx, id, client.CopyFromContainerOptions{SourcePath: filename})
	if err != nil {
		return nil, fmt.Errorf("read container %s path %s: %w", id, filename, err)
	}
	defer copied.Content.Close()
	if err := validateStat(copied.Stat, false); err != nil {
		return nil, fmt.Errorf("read stat: %w", err)
	}
	if copied.Stat.Size < 0 || copied.Stat.Size > maxFileSize {
		return nil, fmt.Errorf("container file exceeds 16 MiB limit")
	}
	reader := tar.NewReader(io.LimitReader(copied.Content, maxFileSize+(1<<20)))
	header, err := reader.Next()
	if err != nil {
		return nil, fmt.Errorf("read tar header: %w", err)
	}
	if header.Typeflag != tar.TypeReg || header.Name != path.Base(filename) || header.Size < 0 || header.Size > maxFileSize {
		return nil, fmt.Errorf("invalid container file tar header")
	}
	data, err := io.ReadAll(io.LimitReader(reader, maxFileSize+1))
	if err != nil || int64(len(data)) != header.Size {
		return nil, fmt.Errorf("truncated container file: %w", err)
	}
	if _, err := reader.Next(); err != io.EOF {
		if err == nil {
			return nil, fmt.Errorf("unexpected extra tar entry")
		}
		return nil, fmt.Errorf("invalid tar end: %w", err)
	}
	return data, nil
}
