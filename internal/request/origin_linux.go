//go:build linux

package request

import (
	"os"
	"strconv"
	"strings"
)

// currentOrigin returns the parent process chain names. Heuristic only: it can be spoofed.
func currentOrigin() []string {
	var names []string
	pid := os.Getppid()
	for i := 0; i < 8 && pid > 1; i++ {
		name, ppid, ok := procStat(pid)
		if !ok {
			break
		}
		names = append(names, name)
		pid = ppid
	}
	return names
}

func procStat(pid int) (string, int, bool) {
	data, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return "", 0, false
	}
	s := string(data)
	open, end := strings.IndexByte(s, '('), strings.LastIndexByte(s, ')')
	if open < 0 || end <= open {
		return "", 0, false
	}
	rest := strings.Fields(s[end+1:])
	if len(rest) < 2 {
		return "", 0, false
	}
	ppid, err := strconv.Atoi(rest[1])
	if err != nil {
		return "", 0, false
	}
	return s[open+1 : end], ppid, true
}
