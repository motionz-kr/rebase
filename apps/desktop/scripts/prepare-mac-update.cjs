const { readFileSync, writeFileSync } = require('node:fs');
const { load, dump } = require('js-yaml');

function prepareMacUpdate(info, version) {
  if (info?.version !== version) {
    throw new Error('macOS update manifest version does not match the release');
  }
  const zip = info.files?.find((file) => file.url === info.path && file.url.endsWith('.zip'));
  if (!zip || !zip.sha512 || zip.sha512 !== info.sha512) {
    throw new Error('macOS update manifest must point to the release zip with its checksum');
  }
  // electron-updater compares os.release() (Darwin 22 for macOS 13).
  return { ...info, minimumSystemVersion: '22.0.0' };
}

if (require.main === module) {
  const [manifestPath, tag] = process.argv.slice(2);
  const { version } = require('../package.json');
  if (!manifestPath || tag !== `v${version}`) {
    throw new Error('Pass the generated latest-mac.yml and matching release tag');
  }
  const manifest = load(readFileSync(manifestPath, 'utf8'));
  writeFileSync(manifestPath, dump(prepareMacUpdate(manifest, version)));
}

module.exports = { prepareMacUpdate };
