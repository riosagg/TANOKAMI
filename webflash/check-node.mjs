// Node.js 24 entered LTS at 24.11.0. Direct calls to node do not read npm's engines.
if (!process.version.startsWith('v24.') || !process.release.lts) {
  throw new Error('Node.js 24 LTS が必要です。現在のバージョンは ' + process.version + ' です。');
}
