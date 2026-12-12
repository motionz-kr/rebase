export function isAppRendererURL(url: string, entryURL: string): boolean {
  return url.split('#', 1)[0] === entryURL;
}

export function externalLinkURL(rawURL: string): string | null {
  try {
    const url = new URL(rawURL);
    if (url.protocol === 'http:' || url.protocol === 'https:' || url.protocol === 'mailto:') {
      return url.href;
    }
  } catch {
    return null;
  }
  return null;
}
