package server

import (
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// The user guide has the SHA-256 of a copy worked out with PowerShell's
// Get-FileHash and pasted beside the one the program shows. Get-FileHash
// prints capitals, and a pasted line may carry a space or a line break: the
// page still says the two match. (Needs node; skipped without it.)
func TestThePageMatchesAChecksumPastedFromPowerShell(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed")
	}
	module, err := filepath.Abs(filepath.Join("web", "js", "checksum.js"))
	if err != nil {
		t.Fatal(err)
	}
	script := `
import { compareSHA256 } from ` + "'" + (&url.URL{Scheme: "file", Path: filepath.ToSlash(module)}).String() + "'" + `;
const shown = '851ebd68d7e72d288373aa2bb7c3627449b0880ba337ecefd3c5e21a80fc2917';
const cases = [
  [shown, 'Checksums match.'],
  [shown.toUpperCase(), 'Checksums match.'],
  ['  ' + shown.toUpperCase() + '\r\n', 'Checksums match.'],
  ['0' + shown.slice(1), 'Checksums differ.'],
  [shown.slice(1), 'Enter all 64 hexadecimal characters.'],
  [shown + '0', 'Enter all 64 hexadecimal characters.'],
  ['g' + shown.slice(1), 'Enter all 64 hexadecimal characters.'],
  ['', ''], ['   ', ''],
];
let bad = 0;
for (const [typed, want] of cases) {
  const got = compareSHA256(typed, shown);
  if (got !== want) { bad++; console.log('WRONG', JSON.stringify(typed), '->', JSON.stringify(got), 'want', JSON.stringify(want)); }
}
process.exit(bad ? 1 : 0);
`
	f := filepath.Join(t.TempDir(), "checksum_check.mjs")
	if err := os.WriteFile(f, []byte(script), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(node, f).CombinedOutput(); err != nil {
		t.Errorf("%v\n%s", err, out)
	}
}
