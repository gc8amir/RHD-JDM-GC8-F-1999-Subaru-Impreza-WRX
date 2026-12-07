// Talks to the local program. Every request carries the access token the
// launcher put in the address when it opened this page.

function findToken() {
  const url = new URL(window.location.href);
  const t = url.searchParams.get('t');
  if (t) {
    sessionStorage.setItem('gc8tune-token', t);
    url.searchParams.delete('t');
    window.history.replaceState(null, '', url.pathname + url.search + url.hash);
    return t;
  }
  return sessionStorage.getItem('gc8tune-token') || '';
}

export const token = findToken();

async function request(method, path, body, headers = {}, signal) {
  let resp;
  try {
    resp = await fetch(path, { method, body, headers: { 'X-GC8-Token': token, ...headers }, cache: 'no-store', signal });
  } catch (e) {
    throw new Error('The program is not answering. Is the gc8tune window still open?');
  }
  let data = null;
  const text = await resp.text();
  if (text) {
    try { data = JSON.parse(text); } catch (e) { data = null; }
  }
  if (!resp.ok) {
    const err = new Error((data && data.error) || `The request failed (${resp.status}).`);
    // A step asked for from a screen that no longer shows what the program
    // holds is refused, and the answer carries the state to draw instead.
    if (data && data.stale) { err.stale = true; err.state = data.state || null; }
    throw err;
  }
  return data;
}

export const get = (path, signal) => request('GET', path, undefined, {}, signal);
export const post = (path, body) => request('POST', path, body === undefined ? undefined : JSON.stringify(body), { 'Content-Type': 'application/json' });
export const upload = (path, file) => request('POST', path, file, { 'Content-Type': 'application/octet-stream', 'X-Filename': encodeURIComponent(file.name || 'file') });
export const streamURL = () => `/api/live/stream?t=${encodeURIComponent(token)}`;
// A written draft is named by the SHA-256 of its file, never by its place in
// a list: the link then gives that file or nothing.
export const downloadURL = (sha256) => `/api/draft/download?sha=${encodeURIComponent(sha256)}&t=${encodeURIComponent(token)}`;
export const recordingDownloadURL = (name) => `/api/live/history/download?name=${encodeURIComponent(name)}&t=${encodeURIComponent(token)}`;
