package e2e

import "testing"

// TestNewgroupDescriptionWholeName (D-395): newgroup messages with a list of several groups in
// the body, fed by IHAVE. The description comes from the line that has the whole name of the
// group and a space or tab after it, not from one that only starts with the name.
//
//	desc.a      "desc.abc text", then its own line: gets the text of its own line
//	desc.b      only "desc.bcd text": no description ("?")
//	desc.c      its own line with spaces after the name
//	desc.d      described; a second newgroup with the name alone leaves the description
//	desc.e      the same with the name and a TAB, and nothing after it
//
// Fails on 7.0-REL: desc.a gets "bc Another group.", desc.b "cd Another group.", and
// desc.d and desc.e an empty description.
func TestNewgroupDescriptionWholeName(t *testing.T) {
	st, spool := spoolStore(t)
	s := NewReaderSite(t, ReaderOptions{Spool: spool, Groups: []string{"e2e.test"},
		Files: map[string]string{"dcontrol.ctl": "newgroup:*:*:doit\n"}})
	c := s.Reader(t)
	defer c.ExpectCmd(205, "QUIT")
	newgroup := func(name string, list ...string) []string {
		return controlArticle(t, "newgroup "+name, append([]string{"For your newsgroups file:"}, list...)...)
	}
	feedAndSettle(t, s, st, c,
		newgroup("desc.a", "desc.abc\tAnother group.", "desc.a\tThe real group."),
		newgroup("desc.b", "desc.bcd Another group."),
		newgroup("desc.c", "desc.c  With spaces."),
		newgroup("desc.d", "desc.d\tThe first text."),
		newgroup("desc.d", "desc.d"),
		newgroup("desc.e", "desc.e\tThe first text."),
		newgroup("desc.e", "desc.e\t"),
	)
	got := iscDescriptions(iscList(t, s, "NEWSGROUPS"))
	for group, want := range map[string]string{
		"desc.a": "The real group.",
		"desc.b": "?",
		"desc.c": "With spaces.",
		"desc.d": "The first text.",
		"desc.e": "The first text.",
	} {
		if got[group] != want {
			t.Errorf("%s: description %q, want %q", group, got[group], want)
		}
	}
}
