import assert from 'node:assert/strict';
import { spawnSync } from 'node:child_process';
import { mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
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

// The safety-test list (--must-run). The gate is told the platform and the catalog
// engine of the run, so a test the list tags for another one is not required.
const listFile = fileURLToPath(new URL('./safety-tests.txt', import.meta.url));

function runList(t, listText, results, args = ['--platform', 'linux', '--engine', 'db']) {
  const dir = mkdtempSync(join(tmpdir(), 'obelisk-gate-'));
  t.after(() => rmSync(dir, { recursive: true, force: true }));
  const events = [{ Package: pkg, Action: 'start' }];
  for (const Test of required) events.push({ Package: pkg, Test, Action: 'run' }, { Package: pkg, Test, Action: 'pass' });
  for (const [Test, Action] of Object.entries(results)) {
    if (Action) events.push({ Package: pkg, Test, Action: 'run' }, { Package: pkg, Test, Action });
  }
  events.push({ Package: pkg, Action: 'pass' });
  const events_ = join(dir, 'events.jsonl');
  const list = join(dir, 'safety.txt');
  writeFileSync(events_, events.map(event => JSON.stringify(event)).join('\n') + '\n');
  writeFileSync(list, listText);
  return spawnSync(process.execPath, [gate, events_, '--must-run', list, ...args], { encoding: 'utf8' });
}

const list = '# a group\nTestSafeOne\nTestSafeTwo\n';

test('safety list: passes when every listed test passed', t => {
  const result = runList(t, list, { TestSafeOne: 'pass', TestSafeTwo: 'pass' });
  assert.equal(result.status, 0, result.stdout + result.stderr);
  assert.match(result.stdout, /All 2 safety tests for linux\/db passed/);
});

test('safety list: a missing test fails', t => {
  const result = runList(t, list, { TestSafeOne: 'pass' });
  assert.equal(result.status, 1, result.stdout);
  assert.match(result.stdout, /SAFETY TEST NOT PASSED \(did not run\): TestSafeTwo/);
});

test('safety list: a renamed test fails as one that did not run', t => {
  const result = runList(t, list, { TestSafeOne: 'pass', TestSafeTwoRenamed: 'pass' });
  assert.equal(result.status, 1, result.stdout);
  assert.match(result.stdout, /SAFETY TEST NOT PASSED \(did not run\): TestSafeTwo$/m);
});

test('safety list: a skipped test fails', t => {
  const result = runList(t, list, { TestSafeOne: 'pass', TestSafeTwo: 'skip' });
  assert.equal(result.status, 1, result.stdout);
  assert.match(result.stdout, /SAFETY TEST NOT PASSED \(skip\): TestSafeTwo/);
});

test('safety list: a failed test fails', t => {
  const result = runList(t, list, { TestSafeOne: 'pass', TestSafeTwo: 'fail' });
  assert.equal(result.status, 1, result.stdout);
  assert.match(result.stdout, /SAFETY TEST NOT PASSED \(fail\): TestSafeTwo/);
});

test('safety list: a skip is allowed where the list tags another engine or platform', t => {
  const tagged = 'TestSafeOne\nTestJsonOnly json\nTestWindowsOnly windows\nTestWindowsJson windows json\n';
  const skipped = { TestSafeOne: 'pass', TestJsonOnly: 'skip', TestWindowsOnly: 'skip', TestWindowsJson: 'skip' };
  assert.equal(runList(t, tagged, skipped).status, 0);
  // The same skip on the engine or platform it is tagged for fails.
  const onJson = runList(t, tagged, skipped, ['--platform', 'linux', '--engine', 'json']);
  assert.equal(onJson.status, 1, onJson.stdout);
  assert.match(onJson.stdout, /SAFETY TEST NOT PASSED \(skip\): TestJsonOnly/);
  const onWindows = runList(t, tagged, skipped, ['--platform', 'windows', '--engine', 'db']);
  assert.equal(onWindows.status, 1, onWindows.stdout);
  assert.match(onWindows.stdout, /SAFETY TEST NOT PASSED \(skip\): TestWindowsOnly/);
  assert.doesNotMatch(onWindows.stdout, /SAFETY TEST NOT PASSED.*TestWindowsJson/);
});

test('safety list: an empty list fails', t => {
  for (const text of ['', '# only a comment\n\n']) {
    const result = runList(t, text, {});
    assert.equal(result.status, 1, result.stdout);
    assert.match(result.stderr, /list is empty/);
  }
});

test('safety list: a bad line fails', t => {
  const bad = {
    'a subtest': ['TestSafeOne/sub_case\n', /not a top-level test name/],
    'not a test name': ['safeOne\n', /not a top-level test name/],
    'a name followed by words': ['TestSafeOne because\n', /unknown tag "because"/],
    'a duplicate': ['TestSafeOne\nTestSafeOne\n', /listed twice/],
    'two platforms': ['TestSafeOne windows linux\n', /at most one platform/],
  };
  for (const [why, [text, message]] of Object.entries(bad)) {
    const result = runList(t, text, { TestSafeOne: 'pass' });
    assert.equal(result.status, 1, why + ': ' + result.stdout);
    assert.match(result.stderr, message, why);
  }
});

test('safety list: the run must say its platform and engine', t => {
  const result = runList(t, list, { TestSafeOne: 'pass', TestSafeTwo: 'pass' }, []);
  assert.equal(result.status, 1, result.stdout);
  assert.match(result.stderr, /--platform/);
});

test('safety list: the checked-in list is well formed on every platform and engine', t => {
  const text = readFileSync(listFile, 'utf8');
  const names = text.split(/\r?\n/).filter(l => l && !l.startsWith('#')).map(l => l.split(/\s+/)[0]);
  assert.ok(names.length >= 60, `${names.length} tests listed`);
  // Every listed test passing is a pass; one that did not run is named.
  for (const platform of ['windows', 'linux']) {
    for (const engine of ['db', 'json']) {
      const all = Object.fromEntries(names.map(n => [n, 'pass']));
      const ok = runList(t, text, all, ['--platform', platform, '--engine', engine]);
      assert.equal(ok.status, 0, `${platform}/${engine}: ${ok.stdout}${ok.stderr}`);
      const gone = runList(t, text, { ...all, [names[0]]: undefined }, ['--platform', platform, '--engine', engine]);
      assert.equal(gone.status, 1, gone.stdout);
      assert.match(gone.stdout, new RegExp('SAFETY TEST NOT PASSED \\(did not run\\): ' + names[0]));
    }
  }
});

test('rejects --must-run with no list file', t => {
  const dir = mkdtempSync(join(tmpdir(), 'obelisk-gate-'));
  t.after(() => rmSync(dir, { recursive: true, force: true }));
  const file = join(dir, 'events.jsonl');
  writeFileSync(file, '');
  const result = spawnSync(process.execPath, [gate, file, '--platform', 'linux', '--engine', 'db', '--must-run'], { encoding: 'utf8' });
  assert.equal(result.status, 1, result.stdout);
  assert.match(result.stderr, /--must-run needs the list file/);
});

test('safety list: a skipped subtest of a listed test fails', t => {
  const result = runList(t, list, { TestSafeOne: 'pass', 'TestSafeOne/part_two': 'skip', TestSafeTwo: 'pass' });
  assert.equal(result.status, 1, result.stdout);
  assert.match(result.stdout, /SAFETY TEST HAS A SKIPPED SUBTEST: TestSafeOne \(TestSafeOne\/part_two\)/);
});

test('safety list: a passing subtest, or a skipped subtest of an unlisted test, is fine', t => {
  const result = runList(t, list, { TestSafeOne: 'pass', 'TestSafeOne/a': 'pass', TestSafeTwo: 'pass', 'TestOther/b': 'skip' });
  assert.equal(result.status, 0, result.stdout + result.stderr);
});

test('safety list: a listed test must pass in every package that has it', t => {
  const other = pkg + '/other';
  const dir = mkdtempSync(join(tmpdir(), 'obelisk-gate-'));
  t.after(() => rmSync(dir, { recursive: true, force: true }));
  const events = [
    ...[pkg, other].flatMap(Package => [
      { Package, Action: 'start' },
      ...(Package === pkg ? required : []).flatMap(Test => [{ Package, Test, Action: 'run' }, { Package, Test, Action: 'pass' }]),
      { Package, Test: 'TestSafeOne', Action: 'run' },
      { Package, Test: 'TestSafeOne', Action: Package === pkg ? 'pass' : 'skip' },
      { Package, Action: 'pass' },
    ]),
  ];
  const file = join(dir, 'events.jsonl');
  writeFileSync(file, events.map(event => JSON.stringify(event)).join('\n') + '\n');
  writeFileSync(join(dir, 'list.txt'), 'TestSafeOne\n');
  const result = spawnSync(process.execPath, [gate, file, '--must-run', join(dir, 'list.txt'), '--platform', 'linux', '--engine', 'db'], { encoding: 'utf8' });
  assert.equal(result.status, 1, result.stdout);
  assert.match(result.stdout, /SAFETY TEST NOT PASSED \(skip\): TestSafeOne/);
});

test('--platform or --engine without --must-run fails', t => {
  const dir = mkdtempSync(join(tmpdir(), 'obelisk-gate-'));
  t.after(() => rmSync(dir, { recursive: true, force: true }));
  const file = join(dir, 'events.jsonl');
  writeFileSync(file, '');
  for (const args of [['--platform', 'linux'], ['--engine', 'db']]) {
    const result = spawnSync(process.execPath, [gate, file, ...args], { encoding: 'utf8' });
    assert.equal(result.status, 1, result.stdout);
    assert.match(result.stderr, /only go with --must-run/);
  }
});

test('the known Windows failures are not applied to a linux run', t => {
  const result = runList(t, list, { TestSafeOne: 'pass', TestSafeTwo: 'pass' });
  assert.equal(result.status, 0, result.stdout + result.stderr);
  assert.match(result.stdout, /Known Windows failures not applied: this is a linux run/);
  const windows = runList(t, list, { TestSafeOne: 'pass', TestSafeTwo: 'pass' }, ['--platform', 'windows', '--engine', 'db']);
  assert.doesNotMatch(windows.stdout, /not applied/);
});
