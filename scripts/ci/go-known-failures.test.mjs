import assert from 'node:assert/strict';
import { spawnSync } from 'node:child_process';
import { mkdtempSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import test from 'node:test';
import { fileURLToPath } from 'node:url';

const gate = fileURLToPath(new URL('./go-known-failures.mjs', import.meta.url));
const pkg = 'github.com/nathansottung/obelisk';
const required = [
  'TestBuildChunk_UnicodeFilenames_ExactMembers',
  'TestBuildChunk_UnicodeSourceRoot',
  'TestBuildChunk_UnicodeStagingDir',
  'TestBuildChunk_WrongFileSelection_LookalikeNeighbour',
  'TestBuildFilelist_IsNulDelimited',
  'TestBuildRestore_HostileFilenamesRoundTrip',
  'TestBuildRestore_UnicodeRoundTrip',
];

function runGate(t, suffix) {
  const dir = mkdtempSync(join(tmpdir(), 'obelisk-gate-'));
  t.after(() => rmSync(dir, { recursive: true, force: true }));
  const file = join(dir, 'events.jsonl');
  const events = [
    { Package: pkg, Action: 'start' },
    ...required.flatMap(Test => [
      { Package: pkg, Test, Action: 'run' },
      { Package: pkg, Test, Action: 'pass' },
    ]),
    ...suffix,
  ];
  writeFileSync(file, events.map(event => JSON.stringify(event)).join('\n') + '\n');
  return spawnSync(process.execPath, [gate, file], { encoding: 'utf8' });
}

test('accepts a completed package and test stream', t => {
  const result = runGate(t, [{ Package: pkg, Action: 'pass' }]);
  assert.equal(result.status, 0, result.stderr);
});

test('rejects a stream with no package result', t => {
  const result = runGate(t, []);
  assert.equal(result.status, 1, result.stdout);
  assert.match(result.stdout, /PACKAGE DID NOT FINISH/);
});

test('rejects a package result with a test still running', t => {
  const result = runGate(t, [
    { Package: pkg, Test: 'TestStillRunning/subtest', Action: 'run' },
    { Package: pkg, Action: 'pass' },
  ]);
  assert.equal(result.status, 1, result.stdout);
  assert.match(result.stdout, /TEST DID NOT FINISH.*TestStillRunning\/subtest/);
});

test('rejects build failures reported outside the test event stream', t => {
  const result = runGate(t, [
    { Package: pkg, Action: 'pass' },
    { ImportPath: pkg + '/other', Action: 'build-fail' },
  ]);
  assert.equal(result.status, 1, result.stdout);
  assert.match(result.stdout, /BUILD FAILED/);
});
