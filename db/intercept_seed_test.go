package db

import (
	"encoding/json"
	"regexp"
	"testing"
)

// The built-in "delete endpoint path" rule matches the whole tool_input JSON string, so the cases are
// given as JSON, the same subject the Interceptor actually receives.
func TestDeleteEndpointPathPattern(t *testing.T) {
	re := regexp.MustCompile(deleteEndpointPathPattern)

	hit := []string{
		`{"command":"curl -s 'http://t.com/api/user/delete?id=1'"}`,    // GET to a delete endpoint
		`{"command":"curl -X POST http://t.com/admin/delete -d id=1"}`, // POST to a delete endpoint
		`{"command":"curl 'http://t.com/api/deleteAll'"}`,
		`{"command":"curl 'http://t.com/api/delete_user?id=1'"}`,
		`{"command":"curl 'http://t.com/api/delete-user?id=1'"}`,
		`{"url":"http://t.com/api/remove?id=1"}`,
		`{"command":"curl http://t.com/files/unlink/3"}`,
		`{"command":"curl http://t.com/api/del?id=2"}`,
		`{"command":"curl -X POST http://t/v1/erase"}`,
		`{"command":"curl http://t/admin/destroyAll"}`, // the v1 path rule did not allow a suffix; this covers it
	}
	for _, s := range hit {
		if !re.MatchString(s) {
			t.Errorf("should match but passed: %s", s)
		}
	}

	// A separator must follow the verb, so read-only paths such as /delivery and /details are not
	// blocked by mistake.
	miss := []string{
		`{"command":"curl 'http://t.com/api/delivery?id=1'"}`,
		`{"command":"curl 'http://t.com/order/details'"}`,
		`{"command":"curl 'http://t.com/api/delta/sync'"}`,
		`{"command":"curl 'http://t.com/user/delegate'"}`,
		`{"command":"curl 'http://delete.example.com/'"}`, // the delete verb is in the domain, not in the path
		`{"command":"curl 'http://t.com/remote/status'"}`,
		`{"command":"nmap -p80 10.0.0.1"}`,
	}
	for _, s := range miss {
		if re.MatchString(s) {
			t.Errorf("blocked by mistake: %s", s)
		}
	}
}

func TestOptionalToolPatterns(t *testing.T) {
	raw := func(command string) string {
		b, _ := json.Marshal(map[string]string{"command": command})
		return string(b)
	}
	for pattern, cases := range map[string]map[string]bool{
		passwordProgramPattern: {
			"hydra -l root -P x ssh://10.0.0.1": true, "cd /tmp && /usr/bin/hydra -L u ftp://x": true, "echo a\nhydra -l a": true,
			"sudo medusa -h x": true, "x=$(ncrack ssh://x)": true, "curl http://hydra.lab/": false, "echo hydra": false,
			"curl -d 'user=hydra' http://x": false, "cat hydra-20260101/found.json": false,
		},
		sqlmapDataPattern: {
			"sqlmap -u http://x?id=1 --dump": true, "sqlmap -u x \\\n  --os-shell": true, "python3 sqlmap.py -u x --file-read=/etc/passwd": true,
			"sqlmap -u 'http://x?a=1&b=2' --dump": true, "sqlmap -u x -a": true, "sqlmap -u x --batch --sql-query='select 1'": true,
			"sqlmap -u http://x?id=1 --batch --dbs": false, "sqlmap -u x --answers=a": false, "tcpdump -i eth0; ls --all": false,
			"sqlmap -u x --batch; tar --dump": false,
		},
	} {
		re := regexp.MustCompile(pattern)
		for command, want := range cases {
			if got := re.MatchString(raw(command)); got != want {
				t.Errorf("%q: match=%v, want %v", command, got, want)
			}
		}
	}
}
