'use strict';
// Records what Node prints, for the Go tests of this package to compare with. Run it from the repository root:
//
//   node internal/jscompat/testdata/record.js
//
// It rewrites recorded.json beside it. README.md says which Node wrote the file that is checked in.
const fs = require('fs');
const path = require('path');

// The printable ASCII characters, each on its own, in the order that localeCompare gives.
const chars = [];
for (let c = 32; c < 127; c += 1) chars.push(String.fromCharCode(c));
const charOrder = [...chars].sort((a, b) => a.localeCompare(b)).join('');

// Names of the kind that the batch code orders: a repository, a number, and now and then a title.
const names = [
  'acme/alpha#12', 'acme/alpha#9', 'acme/alpha#100', 'acme/alpha-platform#7', 'acme/alpha_platform#7',
  'acme/Alpha#12', 'acme/ALPHA#12', 'acme/alpha.js#3', 'acme/alpha#12 fix: a thing', 'acme/alpha#12 Fix: a thing',
  'acme/beta#1', 'Acme/beta#1', 'acme-internal/beta#1', 'acme_internal/beta#1', 'acme/beta-2#1', 'acme/beta2#1',
  'acme/beta#10', 'acme/beta#2', 'zeta/z#1', 'a/b#1', 'a/b#01', 'a-b/c#1', 'a/b-c#1', 'a/b#c', 'a/bc#1',
  'ab', 'aB', 'Ab', 'AB', 'a b', 'a-b', 'a_b', 'a.b', 'a/b', 'a#b', 'a', 'A', 'b', 'B', '', ' ', '0', '9', '10',
  'x/y#1', 'x/y-z#1', 'x/y#-1', 'tab\there', 'tab here', 'line\nbreak', 'kit (2/3)', 'kit [2/3]', 'kit {2/3}',
  '$cost', '~home', '@team', '#tag', '%rate', '&and', '*star', '+plus', '=eq', '<lt', '>gt', '|pipe', '^hat', '`tick',
];
const nameOrder = [...names].sort((a, b) => a.localeCompare(b));

// Pairs whose order is not told by a sort of the whole list, because a sort keeps equal names in place.
const pairs = [
  ['a', 'A'], ['aB', 'Ab'], ['ab', 'aB'], ['a-b', 'ab'], ['a b', 'ab'], ['abc', 'abcd'], ['a#10', 'a#9'],
  ['x/y#1', 'x/y-z#1'], ['same', 'same'], ['a\u0001b', 'ab'], ['a\u007fb', 'ab'], ['a', 'a\t'], ['\t', ' '],
  ['\t', '\n'], ['\n', '\u000b'], ['\u000b', '\f'], ['\f', '\r'], ['\r', ' '], [' ', '_'], ['Zebra', 'apple'],
  ['a\u0000', 'a'], ['A-b', 'a-B'], ['a1', 'a!'], ['1', 'a'], ['~', '0'],
].map(([a, b]) => [a, b, Math.sign(a.localeCompare(b))]);

// Numbers, each as its source text and as String(n).
const numberSources = [
  '0', '-0', '1', '-1', '100', '1.5', '-1.5', '0.1', '0.000001', '0.0000001', '1e-7', '-1e-7', '1.5e-7',
  '123456789012345680000', '1e21', '1.5e21', '1e300', '5e-324', '1.7976931348623157e308', '0.30000000000000004',
  '0.3333333333333333', '9007199254740992', '9007199254740993', '12345600', '123.456', '1e20', '999999999999999900000',
  '1000000000000000000000', '0.00001', '0.000011', '4.35', '2.5e-10', '86400000', '1783512000000',
];
const numbers = numberSources.map((s) => [s, String(Number(s))]);

// Which characters JavaScript counts as whitespace, as String.prototype.trim and \s in a pattern see them.
const spaces = [];
for (let c = 0; c <= 0xffff; c += 1) {
  const ch = String.fromCharCode(c);
  const trims = ch.trim() === '';
  if (trims !== /\s/.test(ch)) throw new Error(`trim and \\s differ at ${c}`);
  if (trims) spaces.push(c);
}

// Lengths in UTF-16 units, which is what .length counts.
const lengths = ['', 'plain', 'café', 'cafe\u0301', '−·—', '日本語', '😀', 'a😀b', '👩\u200d👩\u200d👧', '😀😀']
  .map((s) => [s, s.length]);

// JSON.stringify, with an indent of two and with none. The Go test builds the same values.
const values = {
  'null': null,
  'true': true,
  'text': 'plain',
  'escapes': 'quote " backslash \\ slash / newline \n tab \t return \r backspace \b feed \f bell \u0007 escape \u001b unit \u001f del \u007f',
  'html': '<a href="x">&amp;</a>',
  'separators': 'line \u2028 paragraph \u2029 nbsp \u00a0 bom \ufeff',
  'unicode': 'café — 日本語 😀',
  'empty list': [],
  'empty object': {},
  'list': [1, 'two', null, true, [], {}],
  'nested': { b: 1, a: [{ z: null, y: [1, 2] }], c: { d: {} } },
  'undefined member': { kept: 1, gone: undefined, also: null },
  'undefined in a list': [1, undefined, 3],
  'numbers': [0, -0, 1.5, 1e21, 1e-7, NaN, Infinity, -Infinity, 9007199254740992, 12345600],
  // A key that is a whole number would go first in JavaScript, whatever its place. No output of gadfly has one.
  'key order': { zebra: 1, apple: 2, mango: 3 },
  'keys': { 'a "quoted" key': 1, 'tab\tkey': 2 },
};
const json = {};
for (const [name, value] of Object.entries(values)) {
  json[name] = { indented: JSON.stringify(value, null, 2), compact: JSON.stringify(value) };
}

// JSON.parse and then JSON.stringify, which is what a script does that reads a file and writes it back. The Go
// test parses the same text and writes it, and requires the same bytes.
const reparseSources = [
  '{"b":1,"a":[1,2,{"z":null,"y":true}],"c":{"d":{}}}',
  '{"zebra":1,"apple":2,"mango":3}',
  // A key that is a whole number goes first, in the order of the numbers. One that only looks like a number stays.
  '{"b":1,"10":"ten","2":"two","a":2,"01":"not an index","-1":"nor this","1.5":"nor this","4294967294":"last index","4294967295":"past the last"}',
  // A key that is there twice keeps its first place and takes its last value.
  '{"a":1,"b":2,"a":3}',
  '{"launched":[{"ref":"acme/widget#7","wave":1,"terminal_handle":"t-1","pane_key":"tab:leaf","head_sha":"abc","untrusted":false}],"open_prs":{"acme/widget":[]}}',
  '[1, 1.0, 1e2, -0, 0.1, 1e21, 1e-7, 123456789012345678901234567890, 9007199254740993, 1.7976931348623157e308]',
  '"text with \\"quotes\\", a \\n newline, a \\u00e9 and a \\ud83d\\ude00"',
  '  {"spaced" : [ ] , "list":[ null , false ] }  ',
  'null', 'true', '12', '""', '[]', '{}',
  '{"path":"/tmp/a b/c","url":"https://example.com/x?y=1&z=<2>"}',
];
const reparse = reparseSources.map((s) => [s, JSON.stringify(JSON.parse(s), null, 2), JSON.stringify(JSON.parse(s))]);
// Text that JSON.parse refuses.
const unparseable = ['', '{', '[1,]', '{"a":1,}', "{'a':1}", '{"a":1} x', 'undefined', 'NaN', '01', '"open', '[1 2]', '{"a" 1}']
  .map((s) => { try { JSON.parse(s); return [s, false]; } catch { return [s, true]; } });

const recorded = {
  node: process.version,
  icu: process.versions.icu,
  locale: new Intl.Collator().resolvedOptions().locale,
  charOrder, nameOrder, pairs, numbers, spaces, lengths, json, reparse, unparseable,
};
fs.writeFileSync(path.join(__dirname, 'recorded.json'), JSON.stringify(recorded, null, 2) + '\n');
console.log(`recorded with node ${process.version}, icu ${process.versions.icu}, locale ${recorded.locale}`);
