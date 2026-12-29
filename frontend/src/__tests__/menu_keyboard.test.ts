import { describe, it, expect } from 'vitest';
import { getMenuNavigationTarget } from '../utils/menuKeyboard';

describe('menu keyboard navigation', () => {
  it('moves down and wraps at the end', () => {
    expect(getMenuNavigationTarget('ArrowDown', -1, 3)).toEqual({ index: 0, close: false });
    expect(getMenuNavigationTarget('ArrowDown', 0, 3)).toEqual({ index: 1, close: false });
    expect(getMenuNavigationTarget('ArrowDown', 2, 3)).toEqual({ index: 0, close: false });
  });

  it('moves up and wraps at the start', () => {
    expect(getMenuNavigationTarget('ArrowUp', 2, 3)).toEqual({ index: 1, close: false });
    expect(getMenuNavigationTarget('ArrowUp', 0, 3)).toEqual({ index: 2, close: false });
    expect(getMenuNavigationTarget('ArrowUp', -1, 3)).toEqual({ index: 2, close: false });
  });

  it('supports Home and End', () => {
    expect(getMenuNavigationTarget('Home', 2, 4)).toEqual({ index: 0, close: false });
    expect(getMenuNavigationTarget('End', 0, 4)).toEqual({ index: 3, close: false });
  });

  it('closes on Escape and Tab and ignores unrelated keys', () => {
    expect(getMenuNavigationTarget('Escape', 1, 4)?.close).toBe(true);
    expect(getMenuNavigationTarget('Tab', 1, 4)?.close).toBe(true);
    expect(getMenuNavigationTarget('a', 1, 4)).toBeNull();
    expect(getMenuNavigationTarget('ArrowDown', 0, 0)).toBeNull();
  });
});
