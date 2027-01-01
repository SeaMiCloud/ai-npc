// Capture once so an old tab cannot send its local token to another device.
export const gatewayBase = window.location.pathname.match(/^\/app\/[a-f0-9]{64}(?=\/)/)?.[0] ?? '';
