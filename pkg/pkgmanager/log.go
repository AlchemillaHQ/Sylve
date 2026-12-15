// SPDX-License-Identifier: BSD-2-Clause

package pkgmanager

import (
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"unicode"
)

const MaxLogBytes = 8 << 20
const logTailBytes = 1 << 20

type LogWriter struct {
	mu      sync.Mutex
	output  io.Writer
	pending string
	written int
	tail    []string
	held    int
	omitted int
}

func NewLogWriter(output io.Writer) *LogWriter {
	w := &LogWriter{output: output}
	if file, ok := output.(*os.File); ok {
		if info, err := file.Stat(); err == nil {
			w.written = int(min(info.Size(), MaxLogBytes))
		}
	}
	return w
}
func (w *LogWriter) Write(data []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.pending += string(data)
	for {
		index := strings.IndexAny(w.pending, "\r\n")
		// A trailing \r may be the first half of a pty's \r\n.
		if index < 0 || (w.pending[index] == '\r' && index == len(w.pending)-1) {
			break
		}
		next := index + 1
		if w.pending[index] == '\r' && w.pending[next] == '\n' {
			next++
		}
		w.line(w.pending[:index] + "\n")
		w.pending = w.pending[next:]
	}
	if len(w.pending) > 64<<10 {
		w.line("[oversized log line omitted]\n")
		w.pending = ""
	}
	return len(data), nil
}
func (w *LogWriter) line(line string) {
	line = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && r != '\n' && r != '\t' {
			return -1
		}
		return r
	}, Redact(line))
	if len(w.tail) == 0 && w.written+len(line) <= MaxLogBytes-logTailBytes {
		w.written += len(line)
		_, _ = io.WriteString(w.output, line)
		return
	}
	w.tail = append(w.tail, line)
	w.held += len(line)
	for w.held > logTailBytes {
		w.drop()
	}
}

func (w *LogWriter) drop() {
	w.held -= len(w.tail[0])
	w.omitted += len(w.tail[0])
	w.tail = w.tail[1:]
}

func (w *LogWriter) Flush() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.pending != "" {
		w.line(w.pending)
		w.pending = ""
	}
	if len(w.tail) == 0 && w.omitted == 0 {
		return
	}
	room := MaxLogBytes - w.written
	notice := func() string {
		if w.omitted == 0 {
			return ""
		}
		return fmt.Sprintf("[log limit reached: %d bytes omitted]\n", w.omitted)
	}
	for len(w.tail) > 0 && len(notice())+w.held > room {
		w.drop()
	}
	if text := notice(); len(text)+w.held <= room {
		_, _ = io.WriteString(w.output, text)
		for _, line := range w.tail {
			_, _ = io.WriteString(w.output, line)
		}
		w.written += len(text) + w.held
	}
	w.tail, w.held, w.omitted = nil, 0, 0
}
