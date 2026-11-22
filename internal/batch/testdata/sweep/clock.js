'use strict';

// A stand-in for the clock, for the recorded sweep. The batch script reads the time with Date.now() and with
// new Date(), and this gives both the time that SWEEP_NOW names, every time. record.sh loads it before the
// script, with `node --require`. A date that the script makes from a number or a text is not changed.
//
// The times in the answers and on the files of the recording are fixed, so the script's "two hours ago" has
// to be counted from a fixed time too. The Go test hands the same time to the Go code.

const fixed = Date.parse(process.env.SWEEP_NOW ?? '');
if (Number.isNaN(fixed)) throw new Error('clock.js needs SWEEP_NOW, a time such as 2026-08-28T12:00:00Z');

const RealDate = Date;
globalThis.Date = class Date extends RealDate {
  constructor(...args) {
    if (args.length === 0) super(fixed);
    else super(...args);
  }

  static now() {
    return fixed;
  }
};
