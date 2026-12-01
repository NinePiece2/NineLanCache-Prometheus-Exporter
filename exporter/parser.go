package exporter

import (
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"
)

const (
	skipReferer = "http://develancacheui_skipthislogline"
)

var supportedCaches = []string{
	"steam",
	"epicgames",
	"blizzard",
	"riot",
	"xboxlive",
	"wsus",
	"other",
}

type parsedLine struct {
	cache    string
	clientIP string
	result   string
	bytes    uint64
	outcome  string
}

func parseLine(line string) parsedLine {
	fields, err := splitLogLine(line)
	if err != nil || len(fields) != 15 {
		return parsedLine{outcome: "parse_error"}
	}

	if fields[0] == "127.0.0.1" || fields[10] == skipReferer {
		return parsedLine{outcome: "ignored"}
	}

	if _, err := time.Parse("02/Jan/2006:15:04:05 -0700", fields[6]); err != nil {
		return parsedLine{outcome: "parse_error"}
	}
	bytes, err := strconv.ParseUint(fields[9], 10, 64)
	if err != nil {
		return parsedLine{outcome: "parse_error"}
	}
	if fields[0] == "steam" {
		request := strings.Fields(fields[7])
		if len(request) < 2 || !strings.HasPrefix(request[1], "/depot/") {
			return parsedLine{outcome: "parse_error"}
		}
	}

	cache := fields[0]
	if !isSupportedCache(cache) {
		cache = "other"
	}

	clientIP := ""
	if ip := net.ParseIP(fields[1]); ip != nil {
		clientIP = ip.String()
	}

	result := "miss"
	if fields[12] == "HIT" {
		result = "hit"
	}
	return parsedLine{cache: cache, clientIP: clientIP, result: result, bytes: bytes, outcome: "processed"}
}

func isSupportedCache(cache string) bool {
	for _, supported := range supportedCaches {
		if cache == supported {
			return true
		}
	}
	return false
}

func splitLogLine(line string) ([]string, error) {
	fields := make([]string, 0, 15)
	for i := 0; i < len(line); {
		for i < len(line) && line[i] == ' ' {
			i++
		}
		if i == len(line) {
			break
		}

		start := i
		var closing byte
		switch line[i] {
		case '"':
			closing = '"'
			i++
		case '[':
			closing = ']'
			i++
		case '(', '{':
			if line[i] == '(' {
				closing = ')'
			} else {
				closing = '}'
			}
			i++
		}

		if closing != 0 {
			contentStart := i
			escaped := false
			for i < len(line) {
				if escaped {
					escaped = false
					i++
					continue
				}
				if line[i] == '\\' {
					escaped = true
					i++
					continue
				}
				if line[i] == closing {
					fields = append(fields, line[contentStart:i])
					i++
					if i < len(line) && line[i] != ' ' {
						return nil, fmt.Errorf("unexpected character after grouped field")
					}
					break
				}
				i++
			}
			if i > len(line) || len(fields) == 0 || (i == len(line) && line[len(line)-1] != closing) {
				return nil, errors.New("unterminated grouped field")
			}
			continue
		}

		for i < len(line) && line[i] != ' ' {
			i++
		}
		fields = append(fields, line[start:i])
	}
	return fields, nil
}
