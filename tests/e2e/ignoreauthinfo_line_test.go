package e2e

import (
	"testing"

	testkit "github.com/go-while/nntp-testkit"
)

// TestIgnoreAuthInfoLine (D-609): a client logs in as joe where several access lines match its
// address. "open" and "ro" need no login and may only read, "joe" and "joeign" need joe's password
// and may post; open and joeign have ignoreauthinfo. With a wrong password the option counts only
// in the readerdef of the line without a login, wherever that stands: open lets the client in, to
// read, with "!joe" in the log, and ro refuses it with 481. The right password gives the rights of
// the login line. A line that needs a login never lets a wrong password in, with the option or not.
func TestIgnoreAuthInfoLine(t *testing.T) {
	const (
		ignore = "    ignoreauthinfo yes\n"
		defs   = "authdef joe\n    user joe\n    pass pw\nend\n" +
			"authdef other\n    realm b.example\n    user joe\n    pass pw\nend\n" +
			"readerdef ro\n    read yes\nend\n" +
			"readerdef open\n    read yes\n" + ignore + "end\n" +
			"readerdef joe\n    read yes\n    post yes\n    auth joe\nend\n" +
			"readerdef joeign\n    read yes\n    post yes\n    auth joe\n" + ignore + "end\n" +
			"readerdef otherign\n    read yes\n    post yes\n    auth other\n" + ignore + "end\n"
	)
	type login struct {
		pass       string
		want, post int    // the codes of AUTHINFO PASS and, after 281, of POST
		logged     string // the user in the log, after 281
	}
	right, ignored, refused := login{"pw", 281, 340, "joe"}, login{"wrong", 281, 440, "!joe"}, login{"wrong", 481, 0, ""}
	for _, c := range []struct {
		name, lines string
		logins      []login
	}{
		{"option, then a login line", "access * open\naccess * joe\n", []login{ignored, right}},
		{"option, then two login lines", "access * open\naccess * joeign\naccess * joe\n", []login{ignored, right}},
		{"login line, then the option", "access * joe\naccess * open\n", []login{ignored}},
		{"option only in the login line below", "access * ro\naccess * joeign\n", []login{refused, right}},
		{"option only in the login line above", "access * joeign\naccess * ro\n", []login{refused}},
		{"option in a login line alone", "access * joeign\n", []login{refused, right}},
		{"option in a login line of another realm", "access * otherign\naccess * joe\n", []login{right, refused}},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := accessRulesSite(t, defs+c.lines)
			for _, l := range c.logins {
				before := len(loggedUsers(s))
				r := s.Reader(t)
				r.ExpectCmd(381, "AUTHINFO USER joe")
				code, line := r.Cmd("AUTHINFO PASS %s", l.pass)
				post, postLine := 0, ""
				if code == 281 {
					post, postLine = r.Cmd("POST")
				}
				r.Close()
				if code != l.want || post != l.post {
					t.Errorf("password %s: %q, POST %q, want %d and %d", l.pass, line, postLine, l.want, l.post)
				}
				if code != 281 || l.want != 281 {
					continue
				}
				testkit.WaitFor(t, testkit.Deadline(), "the log line of the login", func() bool {
					return len(loggedUsers(s)) > before
				})
				if got := loggedUsers(s)[before]; got != l.logged {
					t.Errorf("password %s: the user is %q in the log, want %q", l.pass, got, l.logged)
				}
			}
		})
	}
}
