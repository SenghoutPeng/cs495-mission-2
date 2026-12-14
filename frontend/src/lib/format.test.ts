import { describe, expect, it } from 'vitest';
import { formatBytes, shortHash } from './format';

describe('format utilities', () => {
  it('formats byte sizes cleanly', () => {
    expect(formatBytes(0)).toBe('0 B');
    expect(formatBytes(512)).toBe('512 B');
    expect(formatBytes(1536)).toBe('1.5 KB');
    expect(formatBytes(5 * 1024 * 1024)).toBe('5.0 MB');
  });

  it('shortens SHA-256 hashes', () => {
    const h = 'a'.repeat(64);
    expect(shortHash(h)).toBe('aaaaaaaaaa...aaaaaa');
    expect(shortHash('')).toBe('—');
  });
});

