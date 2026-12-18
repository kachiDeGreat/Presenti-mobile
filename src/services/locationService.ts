import * as Location from "expo-location";
import { Platform } from "react-native";

export interface LocationCoords {
  latitude: number;
  longitude: number;
  accuracy: number;
}

export interface AcquireLocationOptions {
  onInstantFix?: (coords: LocationCoords) => void;
  preferredAccuracy?: Location.Accuracy;
  timeoutMs?: number;
  /** When true (e.g. attendance punch), never use cached/stale fixes and block mock GPS */
  strictFresh?: boolean;
}

/**
 * Checks if location permissions are granted and device location hardware services (GPS) are on.
 */
export async function checkDeviceLocationStatus(): Promise<{
  permissionGranted: boolean;
  servicesEnabled: boolean;
}> {
  try {
    const { status } = await Location.getForegroundPermissionsAsync();
    let servicesEnabled = true;
    try {
      servicesEnabled = await Location.hasServicesEnabledAsync();
    } catch {
      // Best effort
    }
    return {
      permissionGranted: status === "granted",
      servicesEnabled,
    };
  } catch {
    return {
      permissionGranted: false,
      servicesEnabled: false,
    };
  }
}

/**
 * High-performance, robust GPS acquisition designed for Android & iOS:
 *
 * 1. Checks/requests foreground location permission.
 * 2. Verifies device location services (GPS) toggle.
 *    - On Android, triggers `enableNetworkProviderAsync()` if device location is off or in "Device only" mode.
 * 3. Immediately checks `getLastKnownPositionAsync()`:
 *    - Fires `onInstantFix` callback if cached coordinates are available (0ms latency UI response).
 * 4. Acquires fresh location with smart indoor-friendly fallback:
 *    - Attempts `Accuracy.High` with a 3.5s race timeout.
 *    - If high-accuracy times out (e.g. indoors where satellite lock is blocked) or errors,
 *      immediately falls back to `Accuracy.Balanced` (Google Fused / Wi-Fi / Cell network provider).
 *    - Falls back to `lastKnown` if both live attempts fail.
 */
export async function acquireDeviceCoordinates(
  options?: AcquireLocationOptions
): Promise<LocationCoords> {
  // 1. Permission check
  const { status } = await Location.requestForegroundPermissionsAsync();
  if (status !== "granted") {
    throw new Error(
      "Location permission denied. Please grant location access in your phone App Settings."
    );
  }

  // 2. Hardware GPS / Location Services toggle check
  const servicesEnabled = await Location.hasServicesEnabledAsync().catch(() => true);
  if (!servicesEnabled) {
    if (Platform.OS === "android") {
      try {
        await Location.enableNetworkProviderAsync();
      } catch {
        throw new Error(
          "Device Location is turned off. Please swipe down from your phone's notification bar and turn on the 'Location' (GPS) icon."
        );
      }
    } else {
      throw new Error(
        "Device Location Services are turned off. Please enable Location in your phone Settings."
      );
    }
  }

  const strictFresh = Boolean(options?.strictFresh);

  // 3. Instant Last Known Position:
  //    - Non-strict UI previews: any cached fix fires onInstantFix immediately
  //    - Strict attendance punches: ONLY trust if ultra-fresh (<= 15s old) and not mocked
  let cachedCoords: LocationCoords | null = null;
  try {
    const lastKnown = await Location.getLastKnownPositionAsync();
    if (lastKnown?.coords) {
      if ((lastKnown as any).mocked === true) {
        if (strictFresh) {
          throw new Error(
            "Mock or fake GPS location detected. Please disable GPS spoofing apps to clock in."
          );
        }
      } else {
        const ageMs = lastKnown.timestamp ? Date.now() - lastKnown.timestamp : Infinity;
        const formatted: LocationCoords = {
          latitude: parseFloat(lastKnown.coords.latitude.toFixed(6)),
          longitude: parseFloat(lastKnown.coords.longitude.toFixed(6)),
          accuracy: Math.round(lastKnown.coords.accuracy || 15),
        };
        if (strictFresh && ageMs <= 15_000) {
          return formatted;
        }
        if (!strictFresh) {
          cachedCoords = formatted;
          if (options?.onInstantFix) {
            options.onInstantFix(cachedCoords);
          }
        }
      }
    }
  } catch (lastErr: any) {
    if (String(lastErr?.message || "").includes("Mock or fake GPS")) {
      throw lastErr;
    }
  }

  // Helper: validate freshness and anti-mock on a LocationObject
  const validateFix = (loc: Location.LocationObject | null): Location.LocationObject | null => {
    if (!loc?.coords) return null;
    if ((loc as any).mocked === true) {
      throw new Error(
        "Mock or fake GPS location detected. Please disable GPS spoofing apps to clock in."
      );
    }
    if (strictFresh && loc.timestamp) {
      const ageMs = Date.now() - loc.timestamp;
      if (ageMs > 120_000) {
        // Stale OS-cached location (>120s old) — discard so we force a live fix
        return null;
      }
    }
    return loc;
  };

  // 4. Parallel Fresh Location Acquisition (High GPS + Balanced Fused race so indoors resolves in ~0.5–1.5s)
  const timeoutMs = options?.timeoutMs ?? (strictFresh ? 4500 : 3000);
  let liveLocation: Location.LocationObject | null = await new Promise<Location.LocationObject | null>(
    (resolve, reject) => {
      let settled = false;
      let sub: Location.LocationSubscription | null = null;

      const finish = (loc: Location.LocationObject | null, err?: any) => {
        if (settled) return;
        settled = true;
        clearTimeout(timer);
        sub?.remove();
        if (err) reject(err);
        else resolve(loc);
      };

      const timer = setTimeout(() => finish(null), timeoutMs);

      // Branch A: High-accuracy GNSS fix
      Location.getCurrentPositionAsync({
        accuracy: options?.preferredAccuracy ?? Location.Accuracy.High,
      })
        .then((loc) => {
          const valid = validateFix(loc);
          if (valid) finish(valid);
        })
        .catch((err: any) => {
          if (String(err?.message || "").includes("Mock or fake GPS")) {
            finish(null, err);
          }
        });

      // Branch B: Balanced Fused (Wi-Fi + Cell + GPS) running simultaneously for fast indoor lock
      Location.watchPositionAsync(
        {
          accuracy: Location.Accuracy.Balanced,
          timeInterval: 300,
          distanceInterval: 0,
        },
        (loc) => {
          try {
            const valid = validateFix(loc);
            if (valid) finish(valid);
          } catch (mockErr) {
            finish(null, mockErr);
          }
        }
      )
        .then((subscription) => {
          if (settled) subscription.remove();
          else sub = subscription;
        })
        .catch(() => {});
    }
  );

  // Non-strict indoor fallback to Balanced (never used as stale fallback in strictFresh)
  if (!strictFresh && (!liveLocation || !liveLocation.coords)) {
    try {
      liveLocation = validateFix(
        await Location.getCurrentPositionAsync({
          accuracy: Location.Accuracy.Balanced,
        })
      );
    } catch (balancedErr) {
      console.warn("Balanced location attempt error:", balancedErr);
      liveLocation = null;
    }
  }

  // If we got a valid live position, return it
  if (liveLocation?.coords) {
    return {
      latitude: parseFloat(liveLocation.coords.latitude.toFixed(6)),
      longitude: parseFloat(liveLocation.coords.longitude.toFixed(6)),
      accuracy: Math.round(liveLocation.coords.accuracy || 10),
    };
  }

  // Only allow cached fallback when NOT in strictFresh mode
  if (!strictFresh && cachedCoords) {
    return cachedCoords;
  }

  throw new Error(
    strictFresh
      ? "Could not acquire a fresh live GPS fix. Ensure Location Accuracy is on and step near an open area or connect to the office Wi-Fi."
      : "Could not acquire GPS fix. Please ensure your phone has Location / Google Location Accuracy enabled and try again."
  );
}
