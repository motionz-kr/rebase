const assert = require('node:assert/strict');
const { test } = require('node:test');
const { prepareMacUpdate } = require('./prepare-mac-update.cjs');

test('sets the Darwin floor while preserving the zip update information', () => {
  const zip = { url: 'Rebase-0.40.5-arm64-mac.zip', sha512: 'zip-checksum', size: 123 };
  const info = { version: '0.40.5', path: zip.url, files: [zip], sha512: zip.sha512 };
  assert.deepEqual(prepareMacUpdate(info, '0.40.5'), {
    ...info,
    minimumSystemVersion: '22.0.0',
  });
});

test('rejects a manifest for another version or with mismatched zip metadata', () => {
  const zip = { url: 'Rebase-0.40.5-arm64-mac.zip', sha512: 'zip-checksum' };
  const info = { version: '0.40.5', path: zip.url, files: [zip], sha512: zip.sha512 };
  assert.throws(() => prepareMacUpdate(info, '0.40.6'), /version/);
  assert.throws(() => prepareMacUpdate({ ...info, path: 'Rebase.dmg' }, '0.40.5'), /zip/);
  assert.throws(() => prepareMacUpdate({ ...info, sha512: 'another-checksum' }, '0.40.5'), /zip/);
});
