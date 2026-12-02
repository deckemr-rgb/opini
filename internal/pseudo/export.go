package pseudo

import (
	"net/url"
	"strings"
)

// ExportURL omits public links containing personal identifiers, including
// percent-encoded ones. Identifiers in links cannot be masked in place.
func ExportURL(public string) string {
	if public == "" {
		return ""
	}
	parsed, err := url.Parse(public)
	if err != nil || parsed.Hostname() == "" || parsed.User != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") {
		return ""
	}
	decoded, err := url.PathUnescape(public)
	if err != nil || Mask(decoded) != decoded {
		return ""
	}
	return public
}

// CSVCell protects formulas when spreadsheet applications import CSV.
func CSVCell(value string) string {
	trim := strings.TrimLeft(value, " \t\r\n")
	if strings.HasPrefix(value, "\t") || strings.HasPrefix(value, "\r") || strings.HasPrefix(value, "\n") || (trim != "" && strings.ContainsRune("=+-@", rune(trim[0]))) {
		return "'" + value
	}
	return value
}
