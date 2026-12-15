export const DEFAULT_NETWORK_TIMEOUT_MS = 18000;

/**
 * Races any async operation (e.g. Firebase Auth/Firestore or API call) against a timeout
 * so loading spinners never hang indefinitely on poor or dropped mobile connections.
 */
export function withTimeout<T>(
  promise: Promise<T>,
  timeoutMs: number = DEFAULT_NETWORK_TIMEOUT_MS,
  errorMessage = 'Connection timed out. Please check your internet connection and try again.'
): Promise<T> {
  return new Promise<T>((resolve, reject) => {
    const timer = setTimeout(() => {
      reject(new Error(errorMessage));
    }, timeoutMs);

    promise
      .then((value) => {
        clearTimeout(timer);
        resolve(value);
      })
      .catch((err) => {
        clearTimeout(timer);
        reject(err);
      });
  });
}

/**
 * Wrapper around fetch() that aborts cleanly after timeoutMs with a user-friendly error.
 */
export async function fetchWithTimeout(
  url: string,
  init: RequestInit = {},
  timeoutMs: number = DEFAULT_NETWORK_TIMEOUT_MS,
  errorMessage = 'Connection timed out. Please check your internet connection and try again.'
): Promise<Response> {
  const controller = new AbortController();
  const timer = setTimeout(() => controller.abort(), timeoutMs);

  try {
    return await fetch(url, { ...init, signal: controller.signal });
  } catch (err: any) {
    if (err?.name === 'AbortError') {
      throw new Error(errorMessage);
    }
    throw err;
  } finally {
    clearTimeout(timer);
  }
}
