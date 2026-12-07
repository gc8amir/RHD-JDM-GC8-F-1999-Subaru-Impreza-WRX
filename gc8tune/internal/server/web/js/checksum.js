// What the page says of a SHA-256 typed or pasted beside the one the program
// worked out for a saved recording. PowerShell's Get-FileHash prints the
// digest in capitals; the case of the letters and the space around them do
// not count.
export function compareSHA256(typed, sha256) {
  const value = String(typed).trim().toLowerCase();
  if (!value) return '';
  if (!/^[0-9a-f]{64}$/.test(value)) return 'Enter all 64 hexadecimal characters.';
  return value === sha256 ? 'Checksums match.' : 'Checksums differ.';
}
