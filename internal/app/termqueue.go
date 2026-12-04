package app

import "strings"

// terminalQueue: messages typed in the terminal while Claude was busy and not delivered yet.
// Claude Code logs them as queue-operation entries: enqueue adds one; dequeue (sent as the next
// turn) and remove (absorbed mid-turn, or taken back) drop one. What is left is still waiting.
// System items (task notifications and other <tags>) are not shown.
func terminalQueue(sid string) []map[string]any {
	out := []map[string]any{}
	if !sid36Rx.MatchString(sid) {
		return out
	}
	p := transcriptFor(sid)
	if p == "" {
		return out
	}
	tail, err := readTail(p, 400_000)
	if err != nil {
		return out
	}
	return pendingQueue(strings.ToValidUTF8(string(tail), "�"))
}

func pendingQueue(log string) []map[string]any {
	var q []string
	drop := func(content string) {
		for i, c := range q {
			if c == content {
				q = append(q[:i], q[i+1:]...)
				return
			}
		}
		if content == "" && len(q) > 0 { // dequeue without content: the oldest one went
			q = q[1:]
		}
	}
	for _, line := range strings.Split(log, "\n") {
		if !strings.Contains(line, `"queue-operation"`) {
			continue
		}
		e, ok := decodeJSON([]byte(line))
		if !ok || str(e["type"]) != "queue-operation" {
			continue
		}
		c := str(e["content"])
		switch str(e["operation"]) {
		case "enqueue":
			q = append(q, c)
		case "dequeue", "remove":
			drop(c)
		case "popAll", "clear":
			q = nil
		}
	}
	out := []map[string]any{}
	for _, c := range q {
		if t := strings.TrimSpace(c); t != "" && !strings.HasPrefix(t, "<") {
			out = append(out, map[string]any{"text": runeCut(t, 200), "terminal": true})
		}
	}
	return out
}
