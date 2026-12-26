package tmux

import "os"

// Windows os.Stat records only the path and loads the file ID lazily, when
// os.SameFile first runs, so a Stat taken before the socket was replaced
// would report the replacement's ID. Stat through an open handle records
// the ID of the file that is there now.
func statSocketFile(path string) (os.FileInfo, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	return file.Stat()
}
