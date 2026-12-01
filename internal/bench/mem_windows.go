//go:build windows

package bench

// AvailRAMMiB mengembalikan RAM fisik tersedia (MiB) lewat GlobalMemoryStatusEx
// (memakai sysMem di ram_windows.go agar deklarasi Win32 hanya ada sekali).
func AvailRAMMiB() (int, error) {
	m, err := sysMem()
	if err != nil {
		return 0, err
	}
	return int(m.AvailBytes >> 20), nil
}
