package storage

import (
	"net/http"
	"os"
)

// FilesOnly wraps a file system so that directories can't be opened. Without
// it http.FileServer answers a directory URL with a list of every file in it,
// private videos included.
func FilesOnly(fs http.FileSystem) http.FileSystem {
	return filesOnly{fs}
}

type filesOnly struct{ fs http.FileSystem }

func (f filesOnly) Open(name string) (http.File, error) {
	file, err := f.fs.Open(name)
	if err != nil {
		return nil, err
	}
	info, err := file.Stat()
	if err != nil {
		file.Close()
		return nil, err
	}
	if info.IsDir() {
		file.Close()
		return nil, os.ErrNotExist
	}
	return file, nil
}
