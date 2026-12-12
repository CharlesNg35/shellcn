let anonymous = 0;

// A stable, short channel-key suffix for a panel instance, so request/response
// streams (one query editor per tab) never share a socket with another tab on
// the same source. The same panel key maps to the same suffix, so a re-mounted
// panel resumes its own channel.
export function instanceStreamSuffix(panelKey: string | undefined): string {
  if (!panelKey) {
    anonymous += 1;
    return `i${anonymous.toString(36)}`;
  }
  let hash = 0x811c9dc5;
  for (let i = 0; i < panelKey.length; i += 1) {
    hash ^= panelKey.charCodeAt(i);
    hash = Math.imul(hash, 0x01000193);
  }
  return `p${(hash >>> 0).toString(36)}`;
}
