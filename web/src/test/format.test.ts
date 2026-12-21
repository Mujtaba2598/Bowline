import { describe, expect, it } from 'vitest';
import { fmtBytes, fmtCPU, fmtPct, parseCPU, parseMemory, splitCommandLine, timeAgo } from '../format';

describe('format helpers', () => {
  it('parses CPU quantities', () => {
    expect(parseCPU('250m')).toBe(250);
    expect(parseCPU('1')).toBe(1000);
    expect(parseCPU('1.5')).toBe(1500);
    expect(Number.isNaN(parseCPU('abc'))).toBe(true);
  });

  it('parses memory quantities', () => {
    expect(parseMemory('64Mi')).toBe(64 * 1024 * 1024);
    expect(parseMemory('1Gi')).toBe(1024 * 1024 * 1024);
    expect(parseMemory('512Ki')).toBe(512 * 1024);
    expect(Number.isNaN(parseMemory('x'))).toBe(true);
  });

  it('formats byte and CPU values', () => {
    expect(fmtBytes(1024)).toBe('1.0 KiB');
    expect(fmtBytes(2 * 1024 * 1024 * 1024)).toBe('2.0 GiB');
    expect(fmtCPU(0)).toBe('0');
    expect(fmtCPU(250)).toBe('250m');
    expect(fmtCPU(2000)).toBe('2 CPU');
    expect(fmtPct(12.345)).toBe('12.3%');
  });

  it('splits shell-like command lines with quotes', () => {
    expect(splitCommandLine(`sh -c 'echo hello world; sleep 1'`)).toEqual(['sh', '-c', 'echo hello world; sleep 1']);
    expect(splitCommandLine('echo "a b" c')).toEqual(['echo', 'a b', 'c']);
    expect(splitCommandLine('')).toEqual([]);
    expect(splitCommandLine('one  two')).toEqual(['one', 'two']);
  });

  it('describes how long ago a timestamp was', () => {
    const now = Date.now();
    expect(timeAgo(new Date(now - 5000).toISOString())).toMatch(/^\d+s ago$/);
    expect(timeAgo(undefined)).toBe('—');
  });
});
