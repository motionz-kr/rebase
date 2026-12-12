import { describe, expect, it } from 'vitest';
import { externalLinkURL, isAppRendererURL } from './rendererSecurity';

describe('isAppRendererURL', () => {
  it.each([
    'http://localhost:5173/',
    'file:///Applications/Rebase%20App.app/Contents/Resources/renderer/dist/index.html',
  ])('accepts the renderer entry %s and its in-page links', (entry) => {
    expect(isAppRendererURL(entry, entry)).toBe(true);
    expect(isAppRendererURL(`${entry}#settings`, entry)).toBe(true);
    expect(isAppRendererURL(`${entry}?preview=1`, entry)).toBe(false);
  });

  it('requires the configured document', () => {
    expect(isAppRendererURL('http://localhost:5173/help', 'http://localhost:5173/')).toBe(false);
    expect(isAppRendererURL('file:///tmp/index.html', 'file:///tmp/rebase/index.html')).toBe(false);
    expect(isAppRendererURL('', 'http://localhost:5173/')).toBe(false);
  });
});

describe('externalLinkURL', () => {
  it.each([
    'https://example.com/docs',
    'http://example.com/',
    'mailto:docs@example.com',
  ])('permits %s as an external link', (url) => {
    expect(externalLinkURL(url)).toBe(url);
  });

  it.each(['file:///tmp/notes.html', 'about:blank', '/help', 'not a URL'])('rejects %s', (url) => {
    expect(externalLinkURL(url)).toBeNull();
  });
});
