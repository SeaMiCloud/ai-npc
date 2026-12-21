import { url } from '@kit.ArkTS';

export function normalizeServerAddress(input: string): string {
  const address = input.trim();
  if (!address.toLowerCase().startsWith('https://') || address.slice(8).startsWith('/') ||
    /\s/.test(address) || address.includes('\\') || address.includes('@') ||
    address.includes('?') || address.includes('#')) {
    throw new Error('Enter an HTTPS service URL without credentials, query, or fragment.');
  }
  const parsed = url.URL.parseURL(address);
  if (parsed.protocol !== 'https:' || !parsed.hostname || parsed.username || parsed.password) {
    throw new Error('Enter a valid HTTPS service URL.');
  }
  return parsed.href;
}

export function isServiceNavigation(candidate: string, service: string): boolean {
  try {
    const destination = url.URL.parseURL(candidate);
    return destination.protocol === 'https:' && !destination.username && !destination.password &&
      destination.origin === url.URL.parseURL(service).origin;
  } catch {
    return false;
  }
}
