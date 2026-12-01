package server

import (
	"io/fs"

	ffs "github.com/MontFerret/ferret/v2/pkg/fs"
)

type DistributedFileSystem struct {
}

func (d *DistributedFileSystem) ReadFile(path string) ([]byte, error) {
	//TODO implement me
	panic("implement me")
}

func (d *DistributedFileSystem) Open(path string) (ffs.ReadableFile, error) {
	//TODO implement me
	panic("implement me")
}

func (d *DistributedFileSystem) OpenFile(path string, flag int, perm fs.FileMode) (ffs.WritableFile, error) {
	//TODO implement me
	panic("implement me")
}

func (d *DistributedFileSystem) Stat(path string) (fs.FileInfo, error) {
	//TODO implement me
	panic("implement me")
}

func (d *DistributedFileSystem) Exists(path string) (bool, error) {
	//TODO implement me
	panic("implement me")
}

func (d *DistributedFileSystem) Mkdir(path string, perm fs.FileMode) error {
	//TODO implement me
	panic("implement me")
}

func (d *DistributedFileSystem) MkdirAll(path string, perm fs.FileMode) error {
	//TODO implement me
	panic("implement me")
}

func (d *DistributedFileSystem) WriteFile(path string, data []byte, perm fs.FileMode) error {
	//TODO implement me
	panic("implement me")
}

func (d *DistributedFileSystem) AppendFile(path string, data []byte, perm fs.FileMode) error {
	//TODO implement me
	panic("implement me")
}

func (d *DistributedFileSystem) Remove(path string) error {
	//TODO implement me
	panic("implement me")
}

func (d *DistributedFileSystem) RemoveAll(path string) error {
	//TODO implement me
	panic("implement me")
}
