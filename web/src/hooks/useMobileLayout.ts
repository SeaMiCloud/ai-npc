import { useSyncExternalStore } from 'react';

export const MOBILE_LAYOUT_QUERY = '(max-width: 767px), (max-width: 1023px) and (hover: none) and (pointer: coarse)';

function subscribe(onChange: () => void) {
  const query = window.matchMedia(MOBILE_LAYOUT_QUERY);
  query.addEventListener('change', onChange);
  return () => query.removeEventListener('change', onChange);
}

export function useMobileLayout() {
  return useSyncExternalStore(subscribe, () => window.matchMedia(MOBILE_LAYOUT_QUERY).matches, () => false);
}
