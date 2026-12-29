import { useEffect, useRef, type RefObject } from 'react';

export interface MenuNavigationTarget {
  index: number;
  close: boolean;
}

/**
 * Returns the next focused item for a vertical ARIA menu, or null when the key
 * is not a menu navigation key.
 */
export function getMenuNavigationTarget(
  key: string,
  currentIndex: number,
  count: number
): MenuNavigationTarget | null {
  if (count <= 0) return null;
  switch (key) {
    case 'ArrowDown':
      return {
        index: currentIndex < 0 || currentIndex >= count - 1 ? 0 : currentIndex + 1,
        close: false,
      };
    case 'ArrowUp':
      return {
        index: currentIndex <= 0 ? count - 1 : currentIndex - 1,
        close: false,
      };
    case 'Home':
      return { index: 0, close: false };
    case 'End':
      return { index: count - 1, close: false };
    case 'Escape':
    case 'Tab':
      return { index: currentIndex, close: true };
    default:
      return null;
  }
}

function getMenuItems(menu: HTMLElement): HTMLElement[] {
  return Array.from(menu.querySelectorAll<HTMLElement>('[role="menuitem"]')).filter(
    (item) => !item.hasAttribute('disabled') && item.getAttribute('aria-disabled') !== 'true'
  );
}

/**
 * Gives an open menu initial focus, arrow/Home/End navigation and Escape/Tab
 * closing, restoring focus to the element that was focused before opening.
 */
export function useMenuKeyboard(
  open: boolean,
  menuRef: RefObject<HTMLElement | null>,
  onClose: () => void
): void {
  const onCloseRef = useRef(onClose);
  onCloseRef.current = onClose;

  useEffect(() => {
    if (!open) return;
    const previous =
      document.activeElement instanceof HTMLElement ? document.activeElement : null;

    const timer = window.setTimeout(() => {
      const menu = menuRef.current;
      if (!menu) return;
      const items = getMenuItems(menu);
      if (items.length > 0) items[0].focus();
    }, 0);

    const handleKeyDown = (e: KeyboardEvent) => {
      const menu = menuRef.current;
      if (!menu) return;
      if (e.key === 'Escape') {
        e.preventDefault();
        onCloseRef.current();
        return;
      }
      const active = document.activeElement;
      if (!active || !menu.contains(active)) return;
      const items = getMenuItems(menu);
      if (items.length === 0) return;
      const currentIndex = items.indexOf(active as HTMLElement);
      const target = getMenuNavigationTarget(e.key, currentIndex, items.length);
      if (!target) return;
      e.preventDefault();
      if (target.close) {
        onCloseRef.current();
        return;
      }
      items[target.index]?.focus();
    };

    document.addEventListener('keydown', handleKeyDown);
    return () => {
      window.clearTimeout(timer);
      document.removeEventListener('keydown', handleKeyDown);
      if (previous && previous.isConnected) previous.focus();
    };
  }, [open, menuRef]);
}
