// CI gate for `go test -json` output on Windows. Passes only when the set of failing
// top-level tests is exactly the known list below: a new failure fails the gate,
// and so does a known failure that passed, was skipped or did not run. A package
// failure with no failing test (build error, crash outside a test) also fails, and
// so does a must-pass test that did not pass. Incomplete streams fail the gate.
// Skips are listed; they are not passes.
//
// Usage: node scripts/ci/go-known-failures.mjs GO_TEST_JSON_FILE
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

const [file] = process.argv.slice(2);
if (!file) throw Error('Usage: node scripts/ci/go-known-failures.mjs GO_TEST_JSON_FILE');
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
const status = name => top.find(r => r.test === name)?.action ?? 'did not run';

console.log(`Top-level tests: ${count('pass')} pass, ${count('fail')} fail, ${count('skip')} skip; packages: ${[...packages].map(([p, a]) => p + '=' + a).join(', ') || 'none reported'}`);
console.log(`Skipped (not passes): ${skipped.length}`);
for (const s of skipped) console.log('  SKIP ' + s.test);

const unexpected = failed.filter(t => !known.includes(t));
const missing = known.filter(t => !failed.includes(t));
const failingPackagesWithoutTests = [...packages].filter(([p, a]) => a === 'fail' && !top.some(r => r.pkg === p && r.action === 'fail')).map(([p]) => p);
for (const t of known) console.log(`  KNOWN ${failed.includes(t) ? 'failed as expected' : 'NOT FAILED (' + status(t) + ')'}: ${t}`);
for (const t of unexpected) console.log('  NEW FAILURE: ' + t);
for (const p of failingPackagesWithoutTests) console.log('  PACKAGE FAILED WITHOUT A FAILING TEST: ' + p);
const notPassed = mustPass.filter(t => status(t) !== 'pass');
for (const t of mustPass) console.log(`  MUST PASS ${status(t) === 'pass' ? 'passed' : 'NOT PASSED (' + status(t) + ')'}: ${t}`);
if (!packages.size) console.log('  NO TERMINAL PACKAGE RESULTS');
for (const p of activePackages) console.log('  PACKAGE DID NOT FINISH: ' + p);
for (const t of activeTests) console.log('  TEST DID NOT FINISH: ' + t);
for (const p of buildFailures) console.log('  BUILD FAILED: ' + p);

if (unexpected.length || missing.length || failingPackagesWithoutTests.length || notPassed.length || !packages.size || activePackages.size || activeTests.size || buildFailures.size) {
  console.error(`Gate failed: ${unexpected.length} new failure(s), ${missing.length} known failure(s) did not fail, ${notPassed.length} must-pass test(s) did not pass, ${failingPackagesWithoutTests.length} package(s) failed without a failing test.`);
  process.exit(1);
}
console.log(`Gate passed: failures are exactly the ${known.length} known Windows failures, and the ${mustPass.length} must-pass tests passed.`);
