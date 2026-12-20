// CI gate for `go test -json` output on Windows. Passes only when the set of failing
// top-level tests is exactly the known list below: a new failure fails the gate,
// and so does a known failure that passed, was skipped or did not run. A package
// failure with no failing test (build error, crash outside a test) also fails, and
// so does a must-pass test that did not pass. Incomplete streams fail the gate.
// Skips are listed; they are not passes.
//
// With --must-run LIST (scripts/ci/safety-tests.txt) every listed safety test that
// applies to this run must also have passed: one that did not run (deleted,
// renamed, excluded by a build tag), was skipped or failed fails the gate. The
// run is named with --platform windows|linux and --engine db|json, so a test the
// list tags for another platform or engine is not required here.
//
// Usage: node scripts/ci/go-known-failures.mjs GO_TEST_JSON_FILE
//          [--must-run LIST --platform windows|linux --engine db|json]
import fs from 'node:fs';

// No known Windows failures. Add an entry only for a tracked gap, and remove it
// as it is fixed.
const known = [];

// Tests that once failed here and must now pass: a skip or a missing run fails
// the gate too. The Unicode and hostile tar names under Windows, fixed by
// Obelisk's own tar writer and reader (tarpkg.go).
const mustPass = [
  'TestBuildChunk_UnicodeFilenames_ExactMembers',
  'TestBuildChunk_UnicodeSourceRoot',
  'TestBuildChunk_UnicodeStagingDir',
  'TestBuildChunk_WrongFileSelection_LookalikeNeighbour',
  'TestBuildFilelist_IsNulDelimited',
  'TestBuildRestore_HostileFilenamesRoundTrip',
  'TestBuildRestore_UnicodeRoundTrip',
];

const usage = 'Usage: node scripts/ci/go-known-failures.mjs GO_TEST_JSON_FILE [--must-run LIST --platform windows|linux --engine db|json]';
const platforms = ['windows', 'linux'];
const engines = ['db', 'json'];
const args = process.argv.slice(2);
const options = {};
const positional = [];
for (let i = 0; i < args.length; i++) {
  if (['--must-run', '--platform', '--engine'].includes(args[i])) options[args[i].slice(2)] = args[++i];
  else positional.push(args[i]);
}
const [file] = positional;
if (!file || positional.length > 1) throw Error(usage);
if (!('must-run' in options) && ('platform' in options || 'engine' in options)) {
  console.error('Gate failed: --platform and --engine only go with --must-run');
  process.exit(1);
}

// The safety-test list: one top-level test name per line, then optional tags.
// Returns the names this run must have passed, or throws on a bad list.
function readSafetyList(path, platform, engine) {
  if (!platforms.includes(platform) || !engines.includes(engine)) {
    throw Error('--must-run needs --platform ' + platforms.join('|') + ' and --engine ' + engines.join('|'));
  }
  const seen = new Set();
  const required = [];
  fs.readFileSync(path, 'utf8').split(/\r?\n/).forEach((raw, i) => {
    const line = raw.trim();
    if (!line || line.startsWith('#')) return;
    const [name, ...tags] = line.split(/\s+/);
    const where = `${path}:${i + 1}`;
    if (!/^Test[A-Za-z0-9_]*$/.test(name)) throw Error(`${where}: "${name}" is not a top-level test name`);
    if (seen.has(name)) throw Error(`${where}: ${name} is listed twice`);
    seen.add(name);
    const unknown = tags.filter(t => !platforms.includes(t) && !engines.includes(t));
    if (unknown.length) throw Error(`${where}: unknown tag "${unknown[0]}" (use ${[...platforms, ...engines].join(', ')})`);
    const platformTags = tags.filter(t => platforms.includes(t));
    const engineTags = tags.filter(t => engines.includes(t));
    if (platformTags.length > 1 || engineTags.length > 1) throw Error(`${where}: at most one platform and one engine tag`);
    if ((platformTags.length && platformTags[0] !== platform) || (engineTags.length && engineTags[0] !== engine)) return;
    required.push(name);
  });
  if (!seen.size) throw Error(`${path}: the safety-test list is empty`);
  return required;
}
let safety = [];
if ('must-run' in options) {
  try {
    if (!options['must-run']) throw Error('--must-run needs the list file');
    safety = readSafetyList(options['must-run'], options.platform, options.engine);
  } catch (err) {
    console.error('Gate failed: ' + err.message);
    process.exit(1);
  }
}
const events = fs.readFileSync(file, 'utf8').split(/\r?\n/).filter(l => l.startsWith('{')).map(l => JSON.parse(l));
const final = new Map(); // "pkg test" -> last terminal action
const packages = new Map();
const activePackages = new Set();
const activeTests = new Set();
const buildFailures = new Set();
for (const e of events) {
  if (e.Action === 'build-fail') {
    buildFailures.add(e.ImportPath ?? e.Package ?? '(unknown package)');
  }
  if (!e.Package) continue;
  const finished = ['pass', 'fail', 'skip'].includes(e.Action);
  if (e.Test) {
    activePackages.add(e.Package);
    const key = e.Package + ' ' + e.Test;
    if (e.Action === 'run') activeTests.add(key);
    if (finished) {
      activeTests.delete(key);
      final.set(key, { pkg: e.Package, test: e.Test, action: e.Action });
    }
  } else if (finished) {
    activePackages.delete(e.Package);
    packages.set(e.Package, e.Action);
  } else {
    activePackages.add(e.Package);
  }
}
const top = [...final.values()].filter(r => !r.test.includes('/'));
const count = a => top.filter(r => r.action === a).length;
const failed = top.filter(r => r.action === 'fail').map(r => r.test);
const skipped = top.filter(r => r.action === 'skip');
// A test counts as passed only if it passed in every package that has it.
const status = name => {
  const all = top.filter(r => r.test === name);
  return all.length ? (all.find(r => r.action !== 'pass')?.action ?? 'pass') : 'did not run';
};
// A skipped subtest of a safety test is a skip of part of that test.
const skippedSubtests = name => [...final.values()].filter(r => r.test.startsWith(name + '/') && r.action === 'skip').map(r => r.test);

console.log(`Top-level tests: ${count('pass')} pass, ${count('fail')} fail, ${count('skip')} skip; packages: ${[...packages].map(([p, a]) => p + '=' + a).join(', ') || 'none reported'}`);
console.log(`Skipped (not passes): ${skipped.length}`);
for (const s of skipped) console.log('  SKIP ' + s.test);

// The known failures are the Windows ones: they are not expected on a Linux run.
const knownHere = options.platform === 'linux' ? [] : known;
if (options.platform === 'linux') console.log('Known Windows failures not applied: this is a linux run.');
const unexpected = failed.filter(t => !knownHere.includes(t));
const missing = knownHere.filter(t => !failed.includes(t));
const failingPackagesWithoutTests = [...packages].filter(([p, a]) => a === 'fail' && !top.some(r => r.pkg === p && r.action === 'fail')).map(([p]) => p);
for (const t of knownHere) console.log(`  KNOWN ${failed.includes(t) ? 'failed as expected' : 'NOT FAILED (' + status(t) + ')'}: ${t}`);
for (const t of unexpected) console.log('  NEW FAILURE: ' + t);
for (const p of failingPackagesWithoutTests) console.log('  PACKAGE FAILED WITHOUT A FAILING TEST: ' + p);
const notPassed = mustPass.filter(t => status(t) !== 'pass');
for (const t of mustPass) console.log(`  MUST PASS ${status(t) === 'pass' ? 'passed' : 'NOT PASSED (' + status(t) + ')'}: ${t}`);
const safetyNotPassed = safety.filter(t => status(t) !== 'pass');
for (const t of safetyNotPassed) console.log(`  SAFETY TEST NOT PASSED (${status(t)}): ${t}`);
const safetySkippedSubtests = safety.flatMap(t => skippedSubtests(t).map(sub => [t, sub]));
for (const [t, sub] of safetySkippedSubtests) console.log(`  SAFETY TEST HAS A SKIPPED SUBTEST: ${t} (${sub})`);
if (!packages.size) console.log('  NO TERMINAL PACKAGE RESULTS');
for (const p of activePackages) console.log('  PACKAGE DID NOT FINISH: ' + p);
for (const t of activeTests) console.log('  TEST DID NOT FINISH: ' + t);
for (const p of buildFailures) console.log('  BUILD FAILED: ' + p);

if (unexpected.length || missing.length || failingPackagesWithoutTests.length || notPassed.length || safetyNotPassed.length || safetySkippedSubtests.length || !packages.size || activePackages.size || activeTests.size || buildFailures.size) {
  console.error(`Gate failed: ${unexpected.length} new failure(s), ${missing.length} known failure(s) did not fail, ${notPassed.length} must-pass test(s) did not pass, ${safetyNotPassed.length} of ${safety.length} safety test(s) did not pass, ${safetySkippedSubtests.length} skipped safety subtest(s), ${failingPackagesWithoutTests.length} package(s) failed without a failing test.`);
  process.exit(1);
}
console.log(`Gate passed: failures are exactly the ${known.length} known Windows failures, and the ${mustPass.length} must-pass tests passed.`);
if ('must-run' in options) console.log(`All ${safety.length} safety tests for ${options.platform}/${options.engine} passed.`);
