// Minimal ISO 18004 QR Code encoder (Byte mode, Error Correction Level M, Versions 1..10)
// Renders an inline SVG with light plate compatibility for dark and light themes.

const GF_EXP = new Uint8Array(512);
const GF_LOG = new Uint8Array(256);
(() => {
  let x = 1;
  for (let i = 0; i < 255; i++) {
    GF_EXP[i] = x;
    GF_LOG[x] = i;
    x <<= 1;
    if (x & 0x100) x ^= 0x11d;
  }
  for (let i = 255; i < 512; i++) GF_EXP[i] = GF_EXP[i - 255];
})();

function gfMul(a, b) {
  if (a === 0 || b === 0) return 0;
  return GF_EXP[GF_LOG[a] + GF_LOG[b]];
}

function rsGenerator(ecCount) {
  let poly = [1];
  for (let i = 0; i < ecCount; i++) {
    const next = new Array(poly.length + 1).fill(0);
    const factor = GF_EXP[i];
    for (let j = 0; j < poly.length; j++) {
      next[j] ^= poly[j];
      next[j + 1] ^= gfMul(poly[j], factor);
    }
    poly = next;
  }
  return poly;
}

function rsEncode(data, ecCount) {
  const gen = rsGenerator(ecCount);
  const res = new Uint8Array(data.length + ecCount);
  res.set(data);
  for (let i = 0; i < data.length; i++) {
    const coef = res[i];
    if (coef !== 0) {
      for (let j = 0; j < gen.length; j++) {
        res[i + j] ^= gfMul(gen[j], coef);
      }
    }
  }
  return res.slice(data.length);
}

// Level M capacity & block tables for Versions 1..10 (ISO 18004)
const VERSIONS = [
  null,
  { size: 21, total: 26, data: 16, ecPerBlock: 10, blocks: [16], align: [] },
  { size: 25, total: 44, data: 28, ecPerBlock: 16, blocks: [28], align: [6, 18] },
  { size: 29, total: 70, data: 44, ecPerBlock: 26, blocks: [44], align: [6, 22] },
  { size: 33, total: 100, data: 64, ecPerBlock: 18, blocks: [32, 32], align: [6, 26] },
  { size: 37, total: 134, data: 86, ecPerBlock: 24, blocks: [43, 43], align: [6, 30] },
  { size: 41, total: 172, data: 108, ecPerBlock: 16, blocks: [27, 27, 27, 27], align: [6, 34] },
  { size: 45, total: 196, data: 124, ecPerBlock: 18, blocks: [31, 31, 31, 31], align: [6, 22, 38] },
  { size: 49, total: 242, data: 154, ecPerBlock: 22, blocks: [38, 38, 39, 39], align: [6, 24, 42] },
  { size: 53, total: 292, data: 182, ecPerBlock: 22, blocks: [36, 36, 36, 37, 37], align: [6, 26, 46] },
  { size: 57, total: 346, data: 216, ecPerBlock: 26, blocks: [43, 43, 43, 43, 44], align: [6, 28, 50] }
];

function encodeCodewords(bytes) {
  let ver = -1;
  for (let v = 1; v < VERSIONS.length; v++) {
    const countBits = v <= 9 ? 8 : 16;
    const overheadBytes = Math.ceil((4 + countBits) / 8);
    if (bytes.length + overheadBytes <= VERSIONS[v].data) {
      ver = v;
      break;
    }
  }
  if (ver === -1) throw new Error("QR payload too long");

  const spec = VERSIONS[ver];
  const bits = [];
  const pushBits = (val, len) => {
    for (let i = len - 1; i >= 0; i--) bits.push((val >> i) & 1);
  };

  pushBits(0b0100, 4); // Byte mode
  pushBits(bytes.length, ver <= 9 ? 8 : 16);
  for (const b of bytes) pushBits(b, 8);

  const maxBits = spec.data * 8;
  const term = Math.min(4, maxBits - bits.length);
  pushBits(0, term);
  while (bits.length % 8 !== 0) bits.push(0);

  const dataBytes = [];
  for (let i = 0; i < bits.length; i += 8) {
    let v = 0;
    for (let j = 0; j < 8; j++) v = (v << 1) | bits[i + j];
    dataBytes.push(v);
  }
  const pads = [0xec, 0x11];
  let pi = 0;
  while (dataBytes.length < spec.data) {
    dataBytes.push(pads[pi++ % 2]);
  }

  const dataBlocks = [];
  const ecBlocks = [];
  let offset = 0;
  for (const len of spec.blocks) {
    const slice = dataBytes.slice(offset, offset + len);
    offset += len;
    dataBlocks.push(slice);
    ecBlocks.push(rsEncode(slice, spec.ecPerBlock));
  }

  const out = [];
  const maxDataLen = Math.max(...spec.blocks);
  for (let i = 0; i < maxDataLen; i++) {
    for (const b of dataBlocks) if (i < b.length) out.push(b[i]);
  }
  for (let i = 0; i < spec.ecPerBlock; i++) {
    for (const b of ecBlocks) out.push(b[i]);
  }
  return { ver, spec, codewords: out };
}

function buildMatrix(ver, spec, codewords) {
  const n = spec.size;
  const grid = Array.from({ length: n }, () => new Int8Array(n)); // 0/1
  const fn = Array.from({ length: n }, () => new Uint8Array(n)); // 1 = reserved

  const setFn = (r, c, val) => {
    grid[r][c] = val ? 1 : 0;
    fn[r][c] = 1;
  };

  const drawFinder = (r0, c0) => {
    for (let dr = -1; dr <= 7; dr++) {
      for (let dc = -1; dc <= 7; dc++) {
        const r = r0 + dr, c = c0 + dc;
        if (r < 0 || r >= n || c < 0 || c >= n) continue;
        const on = dr >= 0 && dr <= 6 && dc >= 0 && dc <= 6 &&
          (dr === 0 || dr === 6 || dc === 0 || dc === 6 || (dr >= 2 && dr <= 4 && dc >= 2 && dc <= 4));
        setFn(r, c, on);
      }
    }
  };
  drawFinder(0, 0);
  drawFinder(0, n - 7);
  drawFinder(n - 7, 0);

  // Timing patterns
  for (let i = 8; i < n - 8; i++) {
    const bit = i % 2 === 0;
    setFn(6, i, bit);
    setFn(i, 6, bit);
  }

  // Dark module
  setFn(4 * ver + 9, 8, 1);

  // Alignment patterns (skip only the three corner patterns that
  // would overlap the finder patterns; patterns centered on timing
  // lines are still drawn)
  const centers = spec.align;
  const lastCenter = centers[centers.length - 1];
  for (const r0 of centers) {
    for (const c0 of centers) {
      if ((r0 === centers[0] && c0 === centers[0]) ||
          (r0 === centers[0] && c0 === lastCenter) ||
          (r0 === lastCenter && c0 === centers[0])) continue;
      for (let dr = -2; dr <= 2; dr++) {
        for (let dc = -2; dc <= 2; dc++) {
          const on = Math.abs(dr) === 2 || Math.abs(dc) === 2 || (dr === 0 && dc === 0);
          setFn(r0 + dr, c0 + dc, on);
        }
      }
    }
  }

  // Reserve format info strips
  for (let i = 0; i < 9; i++) {
    if (i !== 6) {
      fn[8][i] = 1;
      fn[i][8] = 1;
    }
  }
  for (let i = n - 8; i < n; i++) fn[8][i] = 1;
  for (let i = n - 7; i < n; i++) fn[i][8] = 1;

  // Version info (V7..V10)
  if (ver >= 7) {
    let rem = ver;
    for (let i = 0; i < 12; i++) rem = (rem << 1) ^ ((rem >> 11) * 0x1f25);
    const vBits = (ver << 12) | rem;
    for (let i = 0; i < 18; i++) {
      const bit = (vBits >> i) & 1;
      const a = Math.floor(i / 3);
      const b = n - 11 + (i % 3);
      setFn(a, b, bit);
      setFn(b, a, bit);
    }
  }

  // Place data bits in zig-zag columns
  let bitIdx = 0;
  const totalBits = codewords.length * 8;
  let up = true;
  for (let col = n - 1; col >= 1; col -= 2) {
    if (col === 6) col = 5;
    for (let step = 0; step < n; step++) {
      const r = up ? n - 1 - step : step;
      for (let dc = 0; dc < 2; dc++) {
        const c = col - dc;
        if (fn[r][c]) continue;
        let bit = 0;
        if (bitIdx < totalBits) {
          bit = (codewords[bitIdx >> 3] >> (7 - (bitIdx & 7))) & 1;
          bitIdx++;
        }
        grid[r][c] = bit;
      }
    }
    up = !up;
  }

  // Evaluate 8 mask patterns
  const maskFn = [
    (r, c) => (r + c) % 2 === 0,
    (r) => r % 2 === 0,
    (_, c) => c % 3 === 0,
    (r, c) => (r + c) % 3 === 0,
    (r, c) => (Math.floor(r / 2) + Math.floor(c / 3)) % 2 === 0,
    (r, c) => ((r * c) % 2 + (r * c) % 3) === 0,
    (r, c) => (((r * c) % 2) + ((r * c) % 3)) % 2 === 0,
    (r, c) => (((r + c) % 2) + ((r * c) % 3)) % 2 === 0
  ];

  const writeFormat = (m, maskId) => {
    const data = (0b00 << 3) | maskId; // EC level M = 00
    let rem = data;
    for (let i = 0; i < 10; i++) rem = (rem << 1) ^ ((rem >> 9) * 0x537);
    const bits = ((data << 10) | rem) ^ 0x5412;
    const coords1 = [[8, 0], [8, 1], [8, 2], [8, 3], [8, 4], [8, 5], [8, 7], [8, 8], [7, 8], [5, 8], [4, 8], [3, 8], [2, 8], [1, 8], [0, 8]];
    const coords2 = [[n - 1, 8], [n - 2, 8], [n - 3, 8], [n - 4, 8], [n - 5, 8], [n - 6, 8], [n - 7, 8], [8, n - 8], [8, n - 7], [8, n - 6], [8, n - 5], [8, n - 4], [8, n - 3], [8, n - 2], [8, n - 1]];
    for (let i = 0; i < 15; i++) {
      const bit = (bits >> (14 - i)) & 1;
      m[coords1[i][0]][coords1[i][1]] = bit;
      m[coords2[i][0]][coords2[i][1]] = bit;
    }
  };

  const penalty = (m) => {
    let score = 0;
    for (let r = 0; r < n; r++) {
      let run = 1;
      for (let c = 1; c < n; c++) {
        if (m[r][c] === m[r][c - 1]) run++;
        else { if (run >= 5) score += 3 + (run - 5); run = 1; }
      }
      if (run >= 5) score += 3 + (run - 5);
    }
    for (let c = 0; c < n; c++) {
      let run = 1;
      for (let r = 1; r < n; r++) {
        if (m[r][c] === m[r - 1][c]) run++;
        else { if (run >= 5) score += 3 + (run - 5); run = 1; }
      }
      if (run >= 5) score += 3 + (run - 5);
    }
    for (let r = 0; r < n - 1; r++) {
      for (let c = 0; c < n - 1; c++) {
        const v = m[r][c];
        if (v === m[r][c + 1] && v === m[r + 1][c] && v === m[r + 1][c + 1]) score += 3;
      }
    }
    return score;
  };

  let bestMask = 0;
  let bestScore = Infinity;
  let bestGrid = null;
  for (let maskId = 0; maskId < 8; maskId++) {
    const candidate = grid.map((row, r) => row.map((v, c) => (fn[r][c] ? v : v ^ (maskFn[maskId](r, c) ? 1 : 0))));
    writeFormat(candidate, maskId);
    const s = penalty(candidate);
    if (s < bestScore) {
      bestScore = s;
      bestMask = maskId;
      bestGrid = candidate;
    }
  }
  void bestMask;
  return bestGrid;
}

export function renderQrSvg(text, px = 176, label = "Enrollment QR code") {
  const bytes = new TextEncoder().encode(text);
  const { ver, spec, codewords } = encodeCodewords(bytes);
  const matrix = buildMatrix(ver, spec, codewords);
  const n = matrix.length;
  const quiet = 2;
  const total = n + quiet * 2;
  const paths = [];
  for (let r = 0; r < n; r++) {
    for (let c = 0; c < n; c++) {
      if (matrix[r][c]) {
        paths.push(`M${c + quiet},${r + quiet}h1v1h-1z`);
      }
    }
  }
  const safeLabel = String(label).replaceAll("&", "&amp;").replaceAll('"', "&quot;").replaceAll("<", "&lt;").replaceAll(">", "&gt;");
  return `<svg width="${px}" height="${px}" viewBox="0 0 ${total} ${total}" shape-rendering="crispEdges" role="img" aria-label="${safeLabel}"><rect width="${total}" height="${total}" fill="#f4f4f4"/><path d="${paths.join("")}" fill="#1c1c1c"/></svg>`;
}
