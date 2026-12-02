package e2e

import "testing"

// TestDoverctlConvertCleanSignal (D-317 with D-311, the merge of #537 with #536): SIGTERM while a
// preloaded strtoll() holds `convert hierarchy crc clean` in the active scan. Expected: exit
// status 1, the interrupt message on stderr, and "Clean skipped: the conversion was interrupted"
// on stdout (the clean does not run, as the man page says).
//   - clean_last_group: held at e2e.zz, the last record; every group handled, the over file of
//     e2e.test converted and nothing else below the group home (the clean did not run).
//   - clean_cut: held at e2e.a, cut before e2e.b.
//
// Fails without the "Clean skipped" line in ScanInterrupted(): the exit there comes before
// main()'s clean gate, so an interrupted convert with clean said nothing about the clean.
func TestDoverctlConvertCleanSignal(t *testing.T) {
	so := preloadShim(t, "scanhold", holdOpendirSource+scanHoldPart)
	for _, tc := range []convertSignalCase{
		{name: "clean_last_group", held: "e2e.zz", args: []string{"convert", "hierarchy", "crc", "clean"},
			stderr: "every group was handled", stdout: "Clean skipped: the conversion was interrupted",
			moreStdout: []string{"Don't forget to set the new hash method in diablo.config"}, moved: true},
		{name: "clean_cut", held: "e2e.a", after: []string{"e2e.b"}, args: []string{"convert", "hierarchy", "crc", "clean"},
			stderr: "before the cut were handled", stdout: "Clean skipped: the conversion was interrupted", anyFiles: true},
	} {
		t.Run(tc.name, func(t *testing.T) { convertSignal(t, so, tc) })
	}
}
