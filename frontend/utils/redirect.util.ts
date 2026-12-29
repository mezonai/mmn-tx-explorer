export function resolveSameOriginUrl(target: unknown, baseUrl: string): URL {
  const root = new URL('/', baseUrl);
  if (typeof target !== 'string') {
    return root;
  }
  try {
    const url = new URL(target, root);
    return url.origin === root.origin && !url.pathname.startsWith('//') ? url : root;
  } catch {
    return root;
  }
}
