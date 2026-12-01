// The map projection of the 3D view (D-242): the same as internal/telemetry/geoproj.go, transverse Mercator on the
// GRS80 ellipsoid with the middle meridian through the track's origin.
const A = 6378137, F = 1 / 298.257222101, N = F / (2 - F), E = Math.sqrt(F * (2 - F));
const R = (A / (1 + N)) * (1 + N ** 2 / 4 + N ** 4 / 64);
const AL = [N / 2 - (2 * N ** 2) / 3 + (5 * N ** 3) / 16 + (41 * N ** 4) / 180, (13 * N ** 2) / 48 - (3 * N ** 3) / 5 + (557 * N ** 4) / 1440, (61 * N ** 3) / 240 - (103 * N ** 4) / 140, (49561 * N ** 4) / 161280];
const BE = [N / 2 - (2 * N ** 2) / 3 + (37 * N ** 3) / 96 - N ** 4 / 360, N ** 2 / 48 + N ** 3 / 15 - (437 * N ** 4) / 1440, (17 * N ** 3) / 480 - (37 * N ** 4) / 840, (4397 * N ** 4) / 161280];
const D = Math.PI / 180;

function forward(lat, lon, lon0) {
  const s = Math.sin(lat * D), l = (lon - lon0) * D, t = Math.sinh(Math.atanh(s) - E * Math.atanh(E * s));
  const xi = Math.atan2(t, Math.cos(l)), eta = Math.asinh(Math.sin(l) / Math.hypot(t, Math.cos(l)));
  let x = xi, y = eta;
  AL.forEach((a, j) => { const k = 2 * (j + 1); x += a * Math.sin(k * xi) * Math.cosh(k * eta); y += a * Math.cos(k * xi) * Math.sinh(k * eta); });
  return [R * y, R * x];
}

function inverse(e, n, lon0) {
  const x = n / R, y = e / R;
  let xi = x, eta = y;
  BE.forEach((b, j) => { const k = 2 * (j + 1); xi -= b * Math.sin(k * x) * Math.cosh(k * y); eta -= b * Math.cos(k * x) * Math.sinh(k * y); });
  const t = Math.sin(xi) / Math.hypot(Math.sinh(eta), Math.cos(xi)), e2 = E * E;
  let tau = t;
  for (let i = 0; i < 6; i++) {
    const sg = Math.sinh(E * Math.atanh((E * tau) / Math.sqrt(1 + tau * tau)));
    const ti = tau * Math.sqrt(1 + sg * sg) - sg * Math.sqrt(1 + tau * tau);
    tau += (((t - ti) / Math.sqrt(1 + ti * ti)) * (1 + (1 - e2) * tau * tau)) / ((1 - e2) * Math.sqrt(1 + tau * tau));
  }
  return [Math.atan(tau) / D, lon0 + Math.atan2(Math.sinh(eta), Math.cos(xi)) / D];
}

// projection of a track: E, N in metres from its origin ↔ latitude and longitude
export function projection(lat0, lon0) {
  const n0 = forward(lat0, lon0, lon0)[1];
  return {
    toEN: (lat, lon) => { const [e, n] = forward(lat, lon, lon0); return [e, n - n0]; },
    toLL: (e, n) => inverse(e, n + n0, lon0),
  };
}
