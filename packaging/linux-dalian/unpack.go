package main

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
)

func main() {
	if len(os.Args) != 3 {
		fmt.Fprintln(os.Stderr, "用法：dalian-unpack-linux-amd64 <压缩包.tar.gz|.tgz|.zip> <新的输出目录>")
		os.Exit(2)
	}
	if err := unpack(os.Args[1], os.Args[2]); err != nil {
		fmt.Fprintln(os.Stderr, "解压失败：", err)
		os.Exit(1)
	}
	fmt.Println("解压完成：", os.Args[2])
}

func unpack(archive, dest string) error {
	target, err := filepath.Abs(dest)
	if err != nil {
		return err
	}
	if _, err := os.Lstat(target); !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("请选择尚不存在的输出目录：%s", target)
	}
	temp, err := os.MkdirTemp(filepath.Dir(target), ".dalian-unpack-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(temp)
	root, err := os.OpenRoot(temp)
	if err != nil {
		return err
	}
	defer root.Close()
	name := strings.ToLower(archive)
	switch {
	case strings.HasSuffix(name, ".zip"):
		err = unpackZip(archive, root)
	case strings.HasSuffix(name, ".tar.gz"), strings.HasSuffix(name, ".tgz"):
		err = unpackTar(archive, root)
	default:
		return errors.New("支持 .tar.gz、.tgz 和 .zip")
	}
	if err != nil {
		return err
	}
	if _, err := os.Lstat(target); !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("输出目录已存在：%s", target)
	}
	return os.Rename(temp, target)
}

func put(root *os.Root, name string, mode fs.FileMode, input io.Reader) error {
	name = strings.TrimSuffix(strings.TrimPrefix(name, "./"), "/")
	if (name == "" || name == ".") && mode.IsDir() {
		return nil
	}
	if !fs.ValidPath(name) || strings.ContainsAny(name, `\:`) {
		return fmt.Errorf("归档路径无效：%q", name)
	}
	if mode.IsDir() {
		return root.MkdirAll(name, 0755)
	}
	if err := root.MkdirAll(path.Dir(name), 0755); err != nil {
		return err
	}
	if mode&fs.ModeSymlink != 0 {
		link, err := io.ReadAll(io.LimitReader(input, 4097))
		if err != nil {
			return err
		}
		dest := string(link)
		if len(link) == 0 || len(link) > 4096 || path.IsAbs(dest) || strings.ContainsAny(dest, `\:`) ||
			!fs.ValidPath(path.Clean(path.Join(path.Dir(name), dest))) {
			return fmt.Errorf("归档链接无效：%q", name)
		}
		return root.Symlink(dest, name)
	}
	if !mode.IsRegular() {
		return fmt.Errorf("不支持的归档条目：%q", name)
	}
	out, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644|(mode.Perm()&0111))
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(out, input)
	return errors.Join(copyErr, out.Close())
}

func unpackTar(name string, root *os.Root) error {
	source, err := os.Open(name)
	if err != nil {
		return err
	}
	defer source.Close()
	gz, err := gzip.NewReader(source)
	if err != nil {
		return err
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	for {
		entry, err := tr.Next()
		if errors.Is(err, io.EOF) {
			_, err = io.Copy(io.Discard, gz)
			return err
		}
		if err != nil {
			return err
		}
		mode := entry.FileInfo().Mode()
		var content io.Reader = tr
		switch entry.Typeflag {
		case tar.TypeDir, tar.TypeReg, tar.TypeRegA:
		case tar.TypeSymlink:
			content = strings.NewReader(entry.Linkname)
		default:
			return fmt.Errorf("不支持的 TAR 条目：%q", entry.Name)
		}
		if err := put(root, entry.Name, mode, content); err != nil {
			return err
		}
	}
}

func unpackZip(name string, root *os.Root) error {
	archive, err := zip.OpenReader(name)
	if err != nil {
		return err
	}
	defer archive.Close()
	for _, entry := range archive.File {
		file, err := entry.Open()
		if err != nil {
			return err
		}
		writeErr := put(root, entry.Name, entry.Mode(), file)
		if err := errors.Join(writeErr, file.Close()); err != nil {
			return err
		}
	}
	return nil
}
