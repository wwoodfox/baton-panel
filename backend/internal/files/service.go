package files

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"
)

// Service 提供文件管理能力，所有路径都被限制在 root 目录内（防越权）。
type Service struct {
	root string
}

func New(root string) *Service {
	return &Service{root: strings.TrimRight(filepath.Clean(root), "/")}
}

// Entry 是一个目录项的元信息。
type Entry struct {
	Name    string    `json:"name"`
	Path    string    `json:"path"` // 相对 root 的路径
	IsDir   bool      `json:"isDir"`
	Size    int64     `json:"size"`
	ModTime time.Time `json:"modTime"`
	Mode    uint32    `json:"mode"`
}

// resolve 把前端传来的相对路径解析成绝对路径，并确保不越出 root。
func (s *Service) resolve(rel string) (string, error) {
	rel = filepath.Clean("/" + rel) // 前导 / 保证 Clean 后是绝对形式
	abs := filepath.Join(s.root, rel)
	if abs != s.root && !strings.HasPrefix(abs, s.root+string(filepath.Separator)) {
		return "", errors.New("路径越权")
	}
	return abs, nil
}

// List 列出目录内容。rel 为空表示 root 本身。
func (s *Service) List(rel string) ([]Entry, error) {
	abs, err := s.resolve(rel)
	if err != nil {
		return nil, err
	}
	infos, err := os.ReadDir(abs)
	if err != nil {
		return nil, err
	}
	var entries []Entry
	for _, info := range infos {
		if strings.HasPrefix(info.Name(), ".") {
			continue
		}
		fi, err := info.Info()
		if err != nil {
			continue
		}
		entries = append(entries, Entry{
			Name:    info.Name(),
			Path:    filepath.Join(rel, info.Name()),
			IsDir:   info.IsDir(),
			Size:    fi.Size(),
			ModTime: fi.ModTime(),
			Mode:    uint32(fi.Mode()),
		})
	}
	sort.SliceStable(entries, func(i, j int) bool {
		if entries[i].IsDir != entries[j].IsDir {
			return entries[i].IsDir
		}
		return entries[i].Name < entries[j].Name
	})
	return entries, nil
}

// Mkdir 创建目录。
func (s *Service) Mkdir(rel string) error {
	abs, err := s.resolve(rel)
	if err != nil {
		return err
	}
	return os.MkdirAll(abs, 0o755)
}

// Rename 重命名/移动。
func (s *Service) Rename(oldRel, newRel string) error {
	oldAbs, err := s.resolve(oldRel)
	if err != nil {
		return err
	}
	newAbs, err := s.resolve(newRel)
	if err != nil {
		return err
	}
	return os.Rename(oldAbs, newAbs)
}

// Remove 删除文件或目录（递归）。
func (s *Service) Remove(rel string) error {
	abs, err := s.resolve(rel)
	if err != nil {
		return err
	}
	return os.RemoveAll(abs)
}

// Open 打开文件用于读取。
func (s *Service) Open(rel string) (*os.File, error) {
	abs, err := s.resolve(rel)
	if err != nil {
		return nil, err
	}
	return os.Open(abs)
}

// Create 创建/截断文件用于写入。
func (s *Service) Create(rel string) (*os.File, error) {
	abs, err := s.resolve(rel)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		return nil, err
	}
	return os.Create(abs)
}

// UploadPath 返回上传目标绝对路径，filename 经 filepath.Base 净化。
func (s *Service) UploadPath(rel, filename string) (string, error) {
	filename = filepath.Base(filename)
	return s.resolve(filepath.Join(rel, filename))
}

// DiskUsage 返回 root 所在文件系统的总/已用空间（字节）。
func (s *Service) DiskUsage() (total, used int64, err error) {
	var stat syscall.Statfs_t
	if err := syscall.Statfs(s.root, &stat); err != nil {
		return 0, 0, err
	}
	total = int64(stat.Blocks) * int64(stat.Bsize)
	used = (int64(stat.Blocks) - int64(stat.Bfree)) * int64(stat.Bsize)
	return total, used, nil
}

// CopyFile 在 root 内复制文件。
func (s *Service) CopyFile(srcRel, dstRel string) error {
	srcAbs, err := s.resolve(srcRel)
	if err != nil {
		return err
	}
	dstAbs, err := s.resolve(dstRel)
	if err != nil {
		return err
	}
	src, err := os.Open(srcAbs)
	if err != nil {
		return err
	}
	defer src.Close()
	if err := os.MkdirAll(filepath.Dir(dstAbs), 0o755); err != nil {
		return err
	}
	dst, err := os.Create(dstAbs)
	if err != nil {
		return err
	}
	defer dst.Close()
	_, err = io.Copy(dst, src)
	return err
}
