<script lang="ts">
  import { onMount, tick } from 'svelte';
  import { SvelteMap } from 'svelte/reactivity';

  // ── Types ──────────────────────────────────────────────────────────────────
  interface ImageFile {
    src: string;
    thumb: string;
    name: string;
    date: Date | null;
    resolution: string | null;
    id: string;
  }
  /** Percent rectangle (0–100). */
  interface Rect {
    x: number;
    y: number;
    w: number;
    h: number;
  }
  /** Control point of a tone curve, both axes 0–255. */
  type Pt = [number, number];
  type CurveChan = 'rgb' | 'r' | 'g' | 'b';
  type Curves = Record<CurveChan, Pt[]>;
  type AnnoKind =
    | 'brush'
    | 'line'
    | 'arrow'
    | 'rect'
    | 'ellipse'
    | 'text'
    | 'blur'
    | 'pixel';
  /**
   * Markup object. Coordinates are NORMALISED to the natural (uncropped,
   * unrotated) image — x/NW, y/NH — so they survive crop, rotate and flip.
   * `size` is a percentage of the image's shorter side (stroke width / font size).
   */
  interface Anno {
    id: number;
    kind: AnnoKind;
    color: string; // #rrggbb
    size: number;
    pts: Pt[]; // brush: many · line/arrow/rect/ellipse: 2 · text: 1 (top-left)
    fill: 0 | 1 | 2; // none · tinted · solid (rect / ellipse)
    text: string;
    bold: boolean;
    outline: boolean;
    amount: number; // blur / pixelate strength 0–100
    soft: number; // blur / pixelate edge softness 0–100
  }
  /**
   * Persisted edit state. `crop` is stored in NATURAL image space (percent of
   * the unrotated / unflipped bitmap) so rotating or flipping after a crop keeps
   * the same pixels. Zoom / pan are view state and are never persisted.
   */
  interface EditState {
    v: number;
    rotation: number; // 0 | 90 | 180 | 270
    flipH: boolean;
    flipV: boolean;
    brightness: number; // 0–200 (100 = normal)
    contrast: number;
    saturation: number;
    hue: number; // 0–360
    temperature: number; // -100 (cool) … 100 (warm)
    tint: number; // -100 (green) … 100 (magenta)
    exposure: number; // -100 … 100  (±2 stops)
    highlights: number; // -100 … 100
    shadows: number;
    whites: number;
    blacks: number;
    lvlBlack: number; // levels: input black point 0–254
    lvlWhite: number; // levels: input white point 1–255
    lvlGamma: number; // levels: midtones ×100 (100 = 1.00)
    sharpen: number; // 0–100
    clarity: number; // 0–100 (large-radius local contrast)
    blur: number; // 0–100
    grain: number; // 0–100
    sepia: number; // 0–100
    grayscale: number; // 0–100
    vignette: number; // 0–100
    invert: boolean;
    crop: Rect | null;
    curves: Curves | null;
    annotations: Anno[];
  }
  type NumKey =
    | 'brightness'
    | 'contrast'
    | 'saturation'
    | 'hue'
    | 'temperature'
    | 'tint'
    | 'exposure'
    | 'highlights'
    | 'shadows'
    | 'whites'
    | 'blacks'
    | 'lvlBlack'
    | 'lvlWhite'
    | 'lvlGamma'
    | 'sharpen'
    | 'clarity'
    | 'blur'
    | 'grain'
    | 'sepia'
    | 'grayscale'
    | 'vignette';
  interface Adjustment {
    key: NumKey;
    label: string;
    min: number;
    max: number;
    def: number;
    group: 'adjust' | 'tone' | 'levels' | 'effects';
    unit?: 'gamma';
  }
  type UploadStatus = 'queued' | 'uploading' | 'done' | 'error';
  interface UploadItem {
    id: number;
    file: File;
    preview: string;
    name: string; // without extension
    ext: string;
    width: number;
    height: number;
    status: UploadStatus;
    progress: number; // 0–1
    error: string;
  }

  // ── Constants ──────────────────────────────────────────────────────────────
  const EDIT_VERSION = 4;
  const IDENT_PTS = (): Pt[] => [
    [0, 0],
    [255, 255],
  ];
  const DEFAULT_EDIT: EditState = {
    v: EDIT_VERSION,
    rotation: 0,
    flipH: false,
    flipV: false,
    brightness: 100,
    contrast: 100,
    saturation: 100,
    hue: 0,
    temperature: 0,
    tint: 0,
    exposure: 0,
    highlights: 0,
    shadows: 0,
    whites: 0,
    blacks: 0,
    lvlBlack: 0,
    lvlWhite: 255,
    lvlGamma: 100,
    sharpen: 0,
    clarity: 0,
    blur: 0,
    grain: 0,
    sepia: 0,
    grayscale: 0,
    vignette: 0,
    invert: false,
    crop: null,
    curves: null,
    annotations: [],
  };
  const ADJUSTMENTS: Adjustment[] = [
    {
      key: 'brightness',
      label: 'Brightness',
      min: 0,
      max: 200,
      def: 100,
      group: 'adjust',
    },
    {
      key: 'contrast',
      label: 'Contrast',
      min: 0,
      max: 200,
      def: 100,
      group: 'adjust',
    },
    {
      key: 'saturation',
      label: 'Saturation',
      min: 0,
      max: 200,
      def: 100,
      group: 'adjust',
    },
    { key: 'hue', label: 'Hue', min: 0, max: 360, def: 0, group: 'adjust' },
    {
      key: 'temperature',
      label: 'Temperature',
      min: -100,
      max: 100,
      def: 0,
      group: 'adjust',
    },
    {
      key: 'tint',
      label: 'Tint',
      min: -100,
      max: 100,
      def: 0,
      group: 'adjust',
    },
    {
      key: 'exposure',
      label: 'Exposure',
      min: -100,
      max: 100,
      def: 0,
      group: 'tone',
    },
    {
      key: 'highlights',
      label: 'Highlights',
      min: -100,
      max: 100,
      def: 0,
      group: 'tone',
    },
    {
      key: 'shadows',
      label: 'Shadows',
      min: -100,
      max: 100,
      def: 0,
      group: 'tone',
    },
    {
      key: 'whites',
      label: 'Whites',
      min: -100,
      max: 100,
      def: 0,
      group: 'tone',
    },
    {
      key: 'blacks',
      label: 'Blacks',
      min: -100,
      max: 100,
      def: 0,
      group: 'tone',
    },
    {
      key: 'lvlBlack',
      label: 'Black point',
      min: 0,
      max: 254,
      def: 0,
      group: 'levels',
    },
    {
      key: 'lvlGamma',
      label: 'Midtones (gamma)',
      min: 10,
      max: 300,
      def: 100,
      group: 'levels',
      unit: 'gamma',
    },
    {
      key: 'lvlWhite',
      label: 'White point',
      min: 1,
      max: 255,
      def: 255,
      group: 'levels',
    },
    {
      key: 'sharpen',
      label: 'Sharpen',
      min: 0,
      max: 100,
      def: 0,
      group: 'effects',
    },
    {
      key: 'clarity',
      label: 'Clarity',
      min: 0,
      max: 100,
      def: 0,
      group: 'effects',
    },
    { key: 'blur', label: 'Blur', min: 0, max: 100, def: 0, group: 'effects' },
    {
      key: 'grain',
      label: 'Grain',
      min: 0,
      max: 100,
      def: 0,
      group: 'effects',
    },
    {
      key: 'vignette',
      label: 'Vignette',
      min: 0,
      max: 100,
      def: 0,
      group: 'effects',
    },
    {
      key: 'sepia',
      label: 'Sepia',
      min: 0,
      max: 100,
      def: 0,
      group: 'effects',
    },
    {
      key: 'grayscale',
      label: 'Grayscale',
      min: 0,
      max: 100,
      def: 0,
      group: 'effects',
    },
  ];
  const adjGroup = (g: Adjustment['group']) =>
    ADJUSTMENTS.filter((a) => a.group === g);
  /** Keys a preset may touch (everything that is plain colour grading). */
  const COLOR_KEYS = [
    'brightness',
    'contrast',
    'saturation',
    'hue',
    'temperature',
    'tint',
    'sepia',
    'grayscale',
    'vignette',
    'invert',
  ] as const;
  type ColorKey = (typeof COLOR_KEYS)[number];
  const EDIT_KEYS = [
    'rotation',
    'flipH',
    'flipV',
    ...ADJUSTMENTS.map((a) => a.key),
    'invert',
    'crop',
    'curves',
    'annotations',
  ] as const;

  const PRESETS: {
    name: string;
    values: Partial<Pick<EditState, ColorKey>>;
  }[] = [
    {
      name: 'Vivid',
      values: { brightness: 103, contrast: 112, saturation: 140 },
    },
    {
      name: 'Warm',
      values: { temperature: 45, saturation: 108, contrast: 104 },
    },
    {
      name: 'Cool',
      values: { temperature: -45, saturation: 105, contrast: 104 },
    },
    { name: 'Fade', values: { brightness: 112, contrast: 85, saturation: 80 } },
    {
      name: 'Vintage',
      values: { sepia: 70, contrast: 105, brightness: 105, vignette: 35 },
    },
    { name: 'B&W', values: { grayscale: 100, contrast: 115 } },
    {
      name: 'Noir',
      values: { grayscale: 100, contrast: 140, brightness: 90, vignette: 50 },
    },
    {
      name: 'Drama',
      values: { contrast: 130, saturation: 85, brightness: 95, vignette: 35 },
    },
    {
      name: 'Sunset',
      values: { temperature: 55, tint: 14, saturation: 125, contrast: 106 },
    },
    {
      name: 'Teal',
      values: { temperature: -32, tint: -12, saturation: 118, contrast: 110 },
    },
    {
      name: 'Dream',
      values: {
        brightness: 108,
        contrast: 92,
        saturation: 115,
        tint: 10,
        vignette: 20,
      },
    },
    {
      name: 'Matte',
      values: { contrast: 88, saturation: 90, brightness: 106, temperature: 8 },
    },
  ];

  const CURVE_PRESETS: { name: string; pts: Pt[] }[] = [
    { name: 'Linear', pts: IDENT_PTS() },
    {
      name: 'Contrast',
      pts: [
        [0, 0],
        [64, 46],
        [192, 210],
        [255, 255],
      ],
    },
    {
      name: 'Lighten',
      pts: [
        [0, 0],
        [128, 152],
        [255, 255],
      ],
    },
    {
      name: 'Darken',
      pts: [
        [0, 0],
        [128, 104],
        [255, 255],
      ],
    },
    {
      name: 'Matte',
      pts: [
        [0, 32],
        [255, 232],
      ],
    },
    {
      name: 'Invert',
      pts: [
        [0, 255],
        [255, 0],
      ],
    },
  ];
  const CURVE_COLORS: Record<CurveChan, string> = {
    rgb: '#e6e6ee',
    r: '#ff5a5a',
    g: '#4cd964',
    b: '#4d8dff',
  };

  const MARK_COLORS = [
    '#ff3b30',
    '#ff9500',
    '#ffd60a',
    '#34c759',
    '#00c7be',
    '#0a84ff',
    '#bf5af2',
    '#ffffff',
    '#8e8e93',
    '#000000',
  ];
  const ANNO_FONT =
    'system-ui, -apple-system, "Segoe UI", Roboto, "Helvetica Neue", Arial, sans-serif';

  // Crop aspect presets (w / h in the *displayed* orientation).
  const RATIOS: { label: string; value: number | 'original' | null }[] = [
    { label: 'Free', value: null },
    { label: 'Original', value: 'original' },
    { label: '1:1', value: 1 },
    { label: '4:3', value: 4 / 3 },
    { label: '3:4', value: 3 / 4 },
    { label: '3:2', value: 3 / 2 },
    { label: '2:3', value: 2 / 3 },
    { label: '16:9', value: 16 / 9 },
    { label: '9:16', value: 9 / 16 },
  ];

  const ZOOM_MIN = 0.2;
  const ZOOM_MAX = 16;
  const STAGE_PAD = 28;
  const EXPORT_TYPES = {
    png: { mime: 'image/png', ext: 'png' },
    jpeg: { mime: 'image/jpeg', ext: 'jpg' },
    webp: { mime: 'image/webp', ext: 'webp' },
  } as const;
  type ExportFormat = keyof typeof EXPORT_TYPES;

  // Upload limits — keep in sync with the Go handler (maxUploadSize).
  const UPLOAD_TYPES: Record<string, string> = {
    'image/png': 'png',
    'image/jpeg': 'jpg',
    'image/webp': 'webp',
    'image/gif': 'gif',
  };
  const MAX_UPLOAD = 64 * 1024 * 1024;

  // ── Small helpers ──────────────────────────────────────────────────────────
  function clamp(v: number, lo: number, hi: number) {
    return Math.min(hi, Math.max(lo, v));
  }
  function mod(a: number, n: number) {
    return ((a % n) + n) % n;
  }
  function snap(e: EditState): EditState {
    return { ...e, crop: e.crop ? { ...e.crop } : null };
  }
  function editKey(e: EditState): string {
    return JSON.stringify(EDIT_KEYS.map((k) => e[k]));
  }
  const DEFAULT_KEY = editKey(DEFAULT_EDIT);
  function isEdited(e: EditState): boolean {
    return editKey(e) !== DEFAULT_KEY;
  }

  // ── Geometry ───────────────────────────────────────────────────────────────
  // Display pipeline (CSS and canvas agree): flip in natural space → rotate
  // clockwise → translate. These map a normalised point between the two spaces.
  type Orient = Pick<EditState, 'rotation' | 'flipH' | 'flipV'>;

  function toDisplay(u: number, v: number, o: Orient): [number, number] {
    if (o.flipH) u = 1 - u;
    if (o.flipV) v = 1 - v;
    switch (o.rotation) {
      case 90:
        return [1 - v, u];
      case 180:
        return [1 - u, 1 - v];
      case 270:
        return [v, 1 - u];
      default:
        return [u, v];
    }
  }
  function toNatural(x: number, y: number, o: Orient): [number, number] {
    let u: number, v: number;
    switch (o.rotation) {
      case 90:
        u = y;
        v = 1 - x;
        break;
      case 180:
        u = 1 - x;
        v = 1 - y;
        break;
      case 270:
        u = 1 - y;
        v = x;
        break;
      default:
        u = x;
        v = y;
    }
    if (o.flipH) u = 1 - u;
    if (o.flipV) v = 1 - v;
    return [u, v];
  }
  function mapRect(
    r: Rect,
    fn: (a: number, b: number) => [number, number],
  ): Rect {
    const [x1, y1] = fn(r.x / 100, r.y / 100);
    const [x2, y2] = fn((r.x + r.w) / 100, (r.y + r.h) / 100);
    return {
      x: Math.min(x1, x2) * 100,
      y: Math.min(y1, y2) * 100,
      w: Math.abs(x2 - x1) * 100,
      h: Math.abs(y2 - y1) * 100,
    };
  }
  const rectToDisplay = (r: Rect, o: Orient) =>
    mapRect(r, (u, v) => toDisplay(u, v, o));
  const rectToNatural = (r: Rect, o: Orient) =>
    mapRect(r, (x, y) => toNatural(x, y, o));

  function sanitizeRect(r: unknown): Rect | null {
    if (!r || typeof r !== 'object') return null;
    const o = r as Record<string, unknown>;
    const [x, y, w, h] = [o.x, o.y, o.w, o.h].map(Number);
    if (![x, y, w, h].every(Number.isFinite)) return null;
    const nx = clamp(x, 0, 100);
    const ny = clamp(y, 0, 100);
    const nw = clamp(w, 0, 100 - nx);
    const nh = clamp(h, 0, 100 - ny);
    if (nw < 0.5 || nh < 0.5) return null;
    return { x: nx, y: ny, w: nw, h: nh };
  }
  /** Integer pixel rectangle in the natural bitmap. Used by preview AND export. */
  function cropPixels(c: Rect, NW: number, NH: number) {
    const sx = clamp(Math.round((c.x / 100) * NW), 0, NW - 1);
    const sy = clamp(Math.round((c.y / 100) * NH), 0, NH - 1);
    const sw = clamp(Math.round((c.w / 100) * NW), 1, NW - sx);
    const sh = clamp(Math.round((c.h / 100) * NH), 1, NH - sy);
    return { sx, sy, sw, sh };
  }

  // ── Normalisation (also migrates old saved edits) ─────────────────────────
  const ANNO_KINDS: AnnoKind[] = [
    'brush',
    'line',
    'arrow',
    'rect',
    'ellipse',
    'text',
    'blur',
    'pixel',
  ];
  /** Blur / pixelate strokes alter the photo itself instead of being drawn on top of it. */
  const isRegion = (a: { kind: AnnoKind }) =>
    a.kind === 'blur' || a.kind === 'pixel';

  function sanitizeCurves(raw: unknown): Curves | null {
    if (!raw || typeof raw !== 'object') return null;
    const o = raw as Record<string, unknown>;
    const out = {} as Curves;
    for (const k of ['rgb', 'r', 'g', 'b'] as CurveChan[]) {
      const arr = Array.isArray(o[k]) ? (o[k] as unknown[]) : [];
      let pts: Pt[] = [];
      for (const p of arr.slice(0, 16)) {
        if (!Array.isArray(p)) continue;
        const x = Number(p[0]);
        const y = Number(p[1]);
        if (Number.isFinite(x) && Number.isFinite(y))
          pts.push([
            clamp(Math.round(x), 0, 255),
            clamp(Math.round(y), 0, 255),
          ]);
      }
      pts.sort((a, b) => a[0] - b[0]);
      pts = pts.filter((p, i) => i === 0 || p[0] > pts[i - 1][0]); // strictly increasing x
      if (pts.length < 2 || pts[0][0] !== 0 || pts[pts.length - 1][0] !== 255)
        pts = IDENT_PTS();
      out[k] = pts;
    }
    return curvesActive(out) ? out : null;
  }

  function sanitizeAnnos(raw: unknown): Anno[] {
    if (!Array.isArray(raw)) return [];
    const out: Anno[] = [];
    const seen = new Set<number>();
    for (const item of raw.slice(0, 200)) {
      if (!item || typeof item !== 'object') continue;
      const o = item as Record<string, unknown>;
      const kind = ANNO_KINDS.find((k) => k === o.kind);
      if (!kind || !Array.isArray(o.pts)) continue;
      const pts: Pt[] = [];
      for (const p of (o.pts as unknown[]).slice(0, 4000)) {
        if (!Array.isArray(p)) continue;
        const x = Number(p[0]);
        const y = Number(p[1]);
        if (Number.isFinite(x) && Number.isFinite(y))
          pts.push([clamp(x, -0.5, 1.5), clamp(y, -0.5, 1.5)]);
      }
      const need =
        kind === 'brush' ||
        kind === 'text' ||
        kind === 'blur' ||
        kind === 'pixel'
          ? 1
          : 2;
      if (pts.length < need) continue;
      let id = Number(o.id);
      if (!Number.isInteger(id) || id < 1 || seen.has(id))
        id = Math.max(0, ...seen) + 1;
      seen.add(id);
      out.push({
        id,
        kind,
        color:
          typeof o.color === 'string' && /^#[0-9a-f]{6}$/i.test(o.color)
            ? o.color
            : '#ff3b30',
        size: clamp(Number(o.size) || 1, 0.1, 40),
        pts,
        fill: o.fill === 1 || o.fill === 2 ? o.fill : 0,
        text: typeof o.text === 'string' ? o.text.slice(0, 500) : '',
        bold: o.bold === true,
        outline: o.outline === true,
        amount: clamp(Math.round(Number(o.amount ?? 50)) || 0, 0, 100),
        soft: clamp(Math.round(Number(o.soft ?? 40)) || 0, 0, 100),
      });
    }
    return out;
  }

  function normalize(raw: unknown): EditState {
    const r = (raw && typeof raw === 'object' ? raw : {}) as Record<
      string,
      unknown
    >;
    const nums = Object.fromEntries(
      ADJUSTMENTS.map((a) => {
        const n = typeof r[a.key] === 'number' ? (r[a.key] as number) : NaN;
        return [a.key, Number.isFinite(n) ? clamp(n, a.min, a.max) : a.def];
      }),
    ) as Record<NumKey, number>;
    if (nums.lvlBlack >= nums.lvlWhite - 1) {
      nums.lvlBlack = 0;
      nums.lvlWhite = 255;
    }
    const rotation = mod(
      Math.round((typeof r.rotation === 'number' ? r.rotation : 0) / 90) * 90,
      360,
    );
    const flipH = r.flipH === true;
    const flipV = r.flipV === true;
    let crop = sanitizeRect(r.crop);
    // Pre-v3 crops were stored in rotated/displayed space → convert to natural.
    if (crop && (typeof r.v !== 'number' || r.v < 3)) {
      crop = sanitizeRect(rectToNatural(crop, { rotation, flipH, flipV }));
    }
    return {
      ...nums,
      v: EDIT_VERSION,
      rotation,
      flipH,
      flipV,
      invert: r.invert === true,
      crop,
      curves: sanitizeCurves(r.curves),
      annotations: sanitizeAnnos(r.annotations),
    };
  }

  // ── Persistence: localStorage cache + remote ──────────────────────────────
  const LS_KEY = 'vrsync-edits-v4';
  const LS_KEYS_OLD = ['vrsync-edits-v2', 'vrsync-edits-v3'];

  function loadAllLocal(): Record<string, EditState> {
    const out: Record<string, EditState> = {};
    for (const key of [...LS_KEYS_OLD, LS_KEY]) {
      try {
        const parsed = JSON.parse(localStorage.getItem(key) ?? '{}');
        for (const [src, raw] of Object.entries(parsed)) {
          const e = normalize(raw);
          if (isEdited(e)) out[src] = e;
        }
      } catch {
        /* ignore corrupt cache */
      }
    }
    return out;
  }
  function saveAllLocal(edits: Record<string, EditState>) {
    try {
      localStorage.setItem(LS_KEY, JSON.stringify(edits));
    } catch {
      /* quota exceeded / private mode */
    }
  }

  // POST images/:id/settings — fire-and-forget (keepalive so it survives page unload)
  function saveRemote(id: string, e: EditState) {
    fetch(`/images/${encodeURIComponent(id)}/settings`, {
      method: 'POST',
      headers: { 'content-type': 'application/json' },
      body: JSON.stringify({ settings: JSON.stringify(e) }),
      keepalive: true,
    }).catch(() => {});
  }
  // GET images/:id/settings → { settings: "<json string>" }; null on any failure
  async function loadRemote(id: string): Promise<EditState | null> {
    try {
      const res = await fetch(`/images/${encodeURIComponent(id)}/settings`);
      if (!res.ok) return null;
      const json = await res.json();
      if (!json?.settings) return null;
      return normalize(JSON.parse(json.settings));
    } catch {
      return null;
    }
  }

  let allEdits = $state.raw<Record<string, EditState>>({});

  function getEdit(src: string): EditState {
    return normalize(allEdits[src]);
  }
  function cacheEdit(src: string, e: EditState) {
    const next = { ...allEdits };
    if (isEdited(e)) next[src] = snap(e);
    else delete next[src];
    allEdits = next;
    saveAllLocal(next);
  }

  // ── Toast ──────────────────────────────────────────────────────────────────
  let toast = $state('');
  let toastTimer: ReturnType<typeof setTimeout>;
  function showToast(msg: string, ms = 3000) {
    toast = msg;
    clearTimeout(toastTimer);
    toastTimer = setTimeout(() => (toast = ''), ms);
  }

  // ── Gallery state ──────────────────────────────────────────────────────────
  let query = $state('');
  let images = $state<ImageFile[]>([]);
  let loadStates = $state<Record<string, 'loading' | 'loaded' | 'error'>>({});
  let syncStatus = $state<'idle' | 'syncing' | 'done' | 'error'>('idle');
  let charCount = $derived(query.length);
  let page = $state(1);
  let hasMore = $state(true);
  let loadingMore = $state(false);
  let sentinel = $state<HTMLDivElement>();
  let deleteTarget = $state<ImageFile | null>(null);
  let deleting = $state(false);
  let deleteError = $state('');
  let exportFormat = $state<ExportFormat>('png');
  let exporting = $state(false);
  let exportScale = $state(100); // percent of the cropped source size
  let exportQuality = $state(92); // JPEG / WebP

  // ── Helpers ────────────────────────────────────────────────────────────────
  function parseFilename(
    path: string,
  ): Pick<ImageFile, 'date' | 'resolution' | 'name'> {
    const name = path.split('/').pop() ?? path;
    const dm = name.match(/(\d{4})-(\d{2})-(\d{2})_(\d{2})-(\d{2})-(\d{2})/);
    const rm = name.match(/(\d{3,5}x\d{3,5})/);
    return {
      name,
      date: dm
        ? new Date(`${dm[1]}-${dm[2]}-${dm[3]}T${dm[4]}:${dm[5]}:${dm[6]}`)
        : null,
      resolution: rm ? rm[1] : null,
    };
  }
  function formatDate(d: Date): string {
    return d.toLocaleString('en-GB', {
      day: '2-digit',
      month: 'short',
      year: 'numeric',
      hour: '2-digit',
      minute: '2-digit',
    });
  }
  function toThumb(src: string): string {
    const parts = src.split('/');
    parts.splice(parts.length - 1, 0, 'thumbnails');
    return parts.join('/');
  }
  function safeBtoa(s: string): string {
    try {
      return btoa(s);
    } catch {
      return encodeURIComponent(s); // btoa throws on non-Latin1 characters
    }
  }
  function parseApiItem(raw: string | { src: string; id?: string }) {
    if (typeof raw === 'string') return { src: raw, id: safeBtoa(raw) };
    return { src: raw.src, id: raw.id ?? safeBtoa(raw.src) };
  }

  // ── Tone: every tonal control folds into ONE lookup table per channel ─────
  // Exposure → levels → highlights/shadows/whites/blacks → curves. The table
  // is applied by an SVG <feComponentTransfer>, which is pointwise and so looks
  // identical in the live preview (CSS filter) and in the export (ctx.filter).
  const curveIdentity = (p: Pt[]) =>
    p.length === 2 &&
    p[0][0] === 0 &&
    p[0][1] === 0 &&
    p[1][0] === 255 &&
    p[1][1] === 255;
  function curvesActive(c: Curves | null): boolean {
    return (
      !!c &&
      (['rgb', 'r', 'g', 'b'] as CurveChan[]).some((k) => !curveIdentity(c[k]))
    );
  }

  /** Monotone cubic (Fritsch–Carlson) through the control points → f(x), x in 0..1. */
  function makeCurve(points: Pt[]): (x: number) => number {
    const p = [...points]
      .sort((a, b) => a[0] - b[0])
      .filter((q, i, arr) => i === 0 || q[0] > arr[i - 1][0]);
    const n = p.length;
    if (n < 2) return (x) => x;
    const xs = p.map((q) => q[0] / 255);
    const ys = p.map((q) => q[1] / 255);
    const h: number[] = [];
    const m: number[] = [];
    for (let i = 0; i < n - 1; i++) {
      h[i] = xs[i + 1] - xs[i];
      m[i] = (ys[i + 1] - ys[i]) / h[i];
    }
    const t: number[] = new Array(n).fill(0);
    t[0] = m[0];
    t[n - 1] = m[n - 2];
    for (let i = 1; i < n - 1; i++)
      t[i] = m[i - 1] * m[i] <= 0 ? 0 : (m[i - 1] + m[i]) / 2;
    for (let i = 0; i < n - 1; i++) {
      if (m[i] === 0) {
        t[i] = t[i + 1] = 0;
        continue;
      }
      const a = t[i] / m[i];
      const b = t[i + 1] / m[i];
      const s = a * a + b * b;
      if (s > 9) {
        const tau = 3 / Math.sqrt(s);
        t[i] = tau * a * m[i];
        t[i + 1] = tau * b * m[i];
      }
    }
    return (x) => {
      if (x <= xs[0]) return ys[0];
      if (x >= xs[n - 1]) return ys[n - 1];
      let lo = 0;
      let hi = n - 1;
      while (hi - lo > 1) {
        const mid = (lo + hi) >> 1;
        if (xs[mid] <= x) lo = mid;
        else hi = mid;
      }
      const u = (x - xs[lo]) / h[lo];
      const u2 = u * u;
      const u3 = u2 * u;
      return clamp(
        (2 * u3 - 3 * u2 + 1) * ys[lo] +
          (u3 - 2 * u2 + u) * h[lo] * t[lo] +
          (-2 * u3 + 3 * u2) * ys[lo + 1] +
          (u3 - u2) * h[lo] * t[lo + 1],
        0,
        1,
      );
    };
  }

  const bump = (y: number, c: number, s: number) =>
    Math.exp(-((y - c) * (y - c)) / (2 * s * s));
  function toneActive(e: EditState): boolean {
    return (
      e.exposure !== 0 ||
      e.highlights !== 0 ||
      e.shadows !== 0 ||
      e.whites !== 0 ||
      e.blacks !== 0 ||
      e.lvlBlack > 0 ||
      e.lvlWhite < 255 ||
      e.lvlGamma !== 100 ||
      curvesActive(e.curves)
    );
  }
  function toneTables(
    e: EditState,
  ): { r: number[]; g: number[]; b: number[] } | null {
    if (!toneActive(e)) return null;
    const gain = 2 ** (e.exposure / 50);
    const b0 = e.lvlBlack / 255;
    const w0 = Math.max(e.lvlWhite, e.lvlBlack + 2) / 255;
    const invGamma = 100 / e.lvlGamma;
    const base: number[] = [];
    let prev = 0;
    for (let k = 0; k < 256; k++) {
      let y = clamp((k / 255) * gain, 0, 1);
      y = clamp((y - b0) / (w0 - b0), 0, 1) ** invGamma;
      y += (e.highlights / 100) * 0.25 * bump(y, 0.78, 0.18);
      y += (e.shadows / 100) * 0.25 * bump(y, 0.22, 0.18);
      y += (e.whites / 100) * 0.15 * bump(y, 0.95, 0.07);
      y += (e.blacks / 100) * 0.15 * bump(y, 0.05, 0.07);
      y = Math.max(prev, clamp(y, 0, 1)); // keep the tone curve monotonic
      prev = y;
      base.push(y);
    }
    const c = e.curves;
    const f = (k: CurveChan) =>
      c && !curveIdentity(c[k]) ? makeCurve(c[k]) : null;
    const [fRgb, fR, fG, fB] = [f('rgb'), f('r'), f('g'), f('b')];
    const chan = (fc: ((x: number) => number) | null) =>
      base.map((v) => {
        let y = v;
        if (fRgb) y = fRgb(y);
        if (fc) y = fc(y);
        return y;
      });
    return { r: chan(fR), g: chan(fG), b: chan(fB) };
  }

  // ── Effects: SVG filter primitives (tone LUT, blur, sharpen, clarity, grain)
  const FX_ATTRS =
    'x="0" y="0" width="1" height="1" color-interpolation-filters="sRGB"';
  function fxActive(e: EditState): boolean {
    return (
      toneActive(e) ||
      e.sharpen > 0 ||
      e.clarity > 0 ||
      e.blur > 0 ||
      e.grain > 0
    );
  }
  /**
   * `basis` is the long side (in px) of the element or canvas the filter runs
   * on. Every radius is a fraction of it, so a 4K export looks like the preview.
   */
  function fxPrimitives(e: EditState, basis: number, lite = false): string {
    const out: string[] = [];
    let last = 'SourceGraphic';
    let n = 0;
    const id = () => `f${n++}`;
    const tone = toneTables(e);
    if (tone) {
      const r = id();
      const tv = (t: number[]) =>
        t.map((v) => Math.round(v * 10000) / 10000).join(' ');
      out.push(
        `<feComponentTransfer in="${last}" result="${r}"><feFuncR type="table" tableValues="${tv(tone.r)}"/><feFuncG type="table" tableValues="${tv(tone.g)}"/><feFuncB type="table" tableValues="${tv(tone.b)}"/></feComponentTransfer>`,
      );
      last = r;
    }
    // Blur with the *sharp* image merged underneath so the borders don't fade out.
    const blurred = (sd: number) => {
      const g = id();
      const m = id();
      out.push(
        `<feGaussianBlur in="${last}" stdDeviation="${sd.toFixed(3)}" result="${g}"/><feMerge result="${m}"><feMergeNode in="${last}"/><feMergeNode in="${g}"/></feMerge>`,
      );
      return m;
    };
    if (lite) return out.join(''); // tone only (used while zooming / panning)
    if (e.blur > 0) last = blurred((e.blur / 100) * 0.02 * basis);
    const unsharp = (sd: number, amount: number) => {
      const m = blurred(sd);
      const r = id();
      out.push(
        `<feComposite in="${last}" in2="${m}" operator="arithmetic" k1="0" k2="${(1 + amount).toFixed(3)}" k3="${(-amount).toFixed(3)}" k4="0" result="${r}"/>`,
      );
      last = r;
    };
    // (Chrome skips Gaussian blurs below ~1px, so the sharpen radius never goes under 1)
    if (e.clarity > 0)
      unsharp(Math.max(4, 0.012 * basis), (e.clarity / 100) * 0.9);
    if (e.sharpen > 0)
      unsharp(Math.max(1.1, 0.0009 * basis), (e.sharpen / 100) * 2.2);
    if (e.grain > 0) {
      const a = (e.grain / 100) * 1.2;
      const f = clamp(0.55 * (1000 / basis), 0.05, 1.5);
      const [n1, n2, r] = [id(), id(), id()];
      out.push(
        `<feTurbulence type="fractalNoise" baseFrequency="${f.toFixed(4)}" numOctaves="1" seed="7" stitchTiles="stitch" result="${n1}"/><feColorMatrix in="${n1}" type="matrix" values="1 0 0 0 0 1 0 0 0 0 1 0 0 0 0 0 0 0 0 1" result="${n2}"/><feComposite in="${last}" in2="${n2}" operator="arithmetic" k1="0" k2="1" k3="${a.toFixed(3)}" k4="${(-a / 2).toFixed(3)}" result="${r}"/>`,
      );
      last = r;
    }
    return out.join('');
  }

  // ── Rendering helpers shared by live preview and export ───────────────────
  // CSS filter strings are used by both the <img>/<canvas> preview and by
  // ctx.filter during export, so what you see is what you download.
  function editToFilter(e: EditState, fxId: string | null = 'vr-fx'): string {
    const f: string[] = [];
    if (e.brightness !== 100) f.push(`brightness(${e.brightness}%)`);
    if (e.contrast !== 100) f.push(`contrast(${e.contrast}%)`);
    if (e.saturation !== 100) f.push(`saturate(${e.saturation}%)`);
    if (e.hue !== 0) f.push(`hue-rotate(${e.hue}deg)`);
    if (e.sepia > 0) f.push(`sepia(${e.sepia}%)`);
    if (e.grayscale > 0) f.push(`grayscale(${e.grayscale}%)`);
    if (e.invert) f.push('invert(100%)');
    if (fxId && fxActive(e)) f.push(`url(#${fxId})`);
    return f.length ? f.join(' ') : 'none';
  }
  /** Temperature / tint is a multiply layer: warm cuts blue, cool cuts red, tint pushes green ↔ magenta. */
  function tempColor(t: number, tint = 0): string | null {
    if (!t && !tint) return null;
    let r = 255;
    let g = 255;
    let b = 255;
    const a = Math.abs(t);
    if (t > 0) {
      g -= a * 0.25;
      b -= a * 0.6;
    } else if (t < 0) {
      r -= a * 0.6;
      g -= a * 0.2;
    }
    if (tint > 0)
      g -= tint * 0.35; // → magenta
    else if (tint < 0) {
      r -= -tint * 0.18; // → green
      b -= -tint * 0.18;
    }
    return `rgb(${Math.round(clamp(r, 0, 255))}, ${Math.round(clamp(g, 0, 255))}, ${Math.round(clamp(b, 0, 255))})`;
  }
  const VIGNETTE_START = 45; // % of the corner radius where darkening begins
  const vignetteAlpha = (v: number) => (v / 100) * 0.85;
  function vignetteBg(v: number): string | null {
    if (!v) return null;
    return `radial-gradient(ellipse farthest-corner at 50% 50%, rgba(0,0,0,0) ${VIGNETTE_START}%, rgba(0,0,0,${vignetteAlpha(v).toFixed(3)}) 100%)`;
  }

  // ── Markup geometry (one source for the SVG preview AND the canvas export) ─
  interface AnnoGeom {
    a: Anno;
    p: Pt[]; // points in natural pixels
    sw: number; // stroke width / font size, natural px
    stroke: string | null; // SVG path data
    fill: string | null;
    head: string | null;
    lines: { s: string; x: number; y: number }[];
    box: { x0: number; y0: number; x1: number; y1: number };
  }
  let measureCtx: CanvasRenderingContext2D | null | undefined;
  function textWidth(s: string, fs: number, bold: boolean): number {
    measureCtx ??= document.createElement('canvas').getContext('2d');
    if (!measureCtx) return s.length * fs * 0.6;
    measureCtx.font = `${bold ? '700 ' : ''}${fs}px ${ANNO_FONT}`;
    return measureCtx.measureText(s).width;
  }
  const r2 = (v: number) => Math.round(v * 100) / 100;
  const outlineColor = (hex: string) => {
    const n = parseInt(hex.slice(1), 16);
    const lum =
      (0.299 * (n >> 16) + 0.587 * ((n >> 8) & 255) + 0.114 * (n & 255)) / 255;
    return lum > 0.6 ? '#000000' : '#ffffff';
  };

  function annoGeom(a: Anno, NW: number, NH: number): AnnoGeom {
    const unit = (Math.min(NW, NH) / 100) * a.size;
    const p = a.pts.map(([x, y]) => [x * NW, y * NH] as Pt);
    const g: AnnoGeom = {
      a,
      p,
      sw: unit,
      stroke: null,
      fill: null,
      head: null,
      lines: [],
      box: { x0: 0, y0: 0, x1: 0, y1: 0 },
    };
    const xs = p.map((q) => q[0]);
    const ys = p.map((q) => q[1]);
    const pad = unit / 2;
    g.box = {
      x0: Math.min(...xs) - pad,
      y0: Math.min(...ys) - pad,
      x1: Math.max(...xs) + pad,
      y1: Math.max(...ys) + pad,
    };
    const M = (q: Pt) => `${r2(q[0])} ${r2(q[1])}`;
    switch (a.kind) {
      case 'blur':
      case 'pixel':
      case 'brush': {
        const q = p.length === 1 ? [p[0], [p[0][0] + 0.01, p[0][1]] as Pt] : p;
        let d = `M${M(q[0])}`;
        if (q.length === 2) d += `L${M(q[1])}`;
        else {
          for (let i = 1; i < q.length - 1; i++) {
            d += `Q${M(q[i])} ${r2((q[i][0] + q[i + 1][0]) / 2)} ${r2((q[i][1] + q[i + 1][1]) / 2)}`;
          }
          d += `L${M(q[q.length - 1])}`;
        }
        g.stroke = d;
        break;
      }
      case 'line':
        g.stroke = `M${M(p[0])}L${M(p[1])}`;
        break;
      case 'arrow': {
        const [p0, p1] = p;
        const dx = p1[0] - p0[0];
        const dy = p1[1] - p0[1];
        const len = Math.hypot(dx, dy);
        if (len < 0.5) {
          g.stroke = `M${M(p0)}L${M(p1)}`;
          break;
        }
        const L = Math.min(unit * 5, len * 0.9);
        const ux = dx / len;
        const uy = dy / len;
        const hx = p1[0] - ux * L;
        const hy = p1[1] - uy * L;
        const w = L * 0.5;
        g.stroke = `M${M(p0)}L${r2(p1[0] - ux * L * 0.7)} ${r2(p1[1] - uy * L * 0.7)}`;
        g.head = `M${M(p1)}L${r2(hx - uy * w)} ${r2(hy + ux * w)}L${r2(hx + uy * w)} ${r2(hy - ux * w)}Z`;
        g.box.x0 -= L * 0.5;
        g.box.y0 -= L * 0.5;
        g.box.x1 += L * 0.5;
        g.box.y1 += L * 0.5;
        break;
      }
      case 'rect': {
        const [x0, x1] = [Math.min(xs[0], xs[1]), Math.max(xs[0], xs[1])];
        const [y0, y1] = [Math.min(ys[0], ys[1]), Math.max(ys[0], ys[1])];
        g.stroke = `M${r2(x0)} ${r2(y0)}H${r2(x1)}V${r2(y1)}H${r2(x0)}Z`;
        if (a.fill) g.fill = g.stroke;
        break;
      }
      case 'ellipse': {
        const cx = (xs[0] + xs[1]) / 2;
        const cy = (ys[0] + ys[1]) / 2;
        const rx = Math.abs(xs[1] - xs[0]) / 2;
        const ry = Math.abs(ys[1] - ys[0]) / 2;
        if (rx > 0.01 && ry > 0.01) {
          g.stroke = `M${r2(cx - rx)} ${r2(cy)}A${r2(rx)} ${r2(ry)} 0 1 0 ${r2(cx + rx)} ${r2(cy)}A${r2(rx)} ${r2(ry)} 0 1 0 ${r2(cx - rx)} ${r2(cy)}Z`;
          if (a.fill) g.fill = g.stroke;
        }
        break;
      }
      case 'text': {
        const fs = unit;
        const lh = fs * 1.25;
        const rows = a.text.split('\n');
        const w = Math.max(
          ...rows.map((s) => textWidth(s, fs, a.bold)),
          fs * 0.5,
        );
        g.lines = rows.map((s, i) => ({
          s,
          x: p[0][0],
          y: p[0][1] + fs * 0.88 + i * lh,
        }));
        g.box = {
          x0: p[0][0],
          y0: p[0][1],
          x1: p[0][0] + w,
          y1: p[0][1] + rows.length * lh,
        };
        break;
      }
    }
    return g;
  }

  function segDist(px: number, py: number, a: Pt, b: Pt): number {
    const dx = b[0] - a[0];
    const dy = b[1] - a[1];
    const l2 = dx * dx + dy * dy;
    const t = l2 ? clamp(((px - a[0]) * dx + (py - a[1]) * dy) / l2, 0, 1) : 0;
    return Math.hypot(px - (a[0] + t * dx), py - (a[1] + t * dy));
  }
  /** Does the natural-pixel point (x, y) touch this object (within `tol` px)? */
  function annoHit(g: AnnoGeom, x: number, y: number, tol: number): boolean {
    const { a, p, sw, box } = g;
    const reach = sw / 2 + tol;
    switch (a.kind) {
      case 'blur':
      case 'pixel':
      case 'brush':
        if (p.length === 1)
          return Math.hypot(x - p[0][0], y - p[0][1]) <= reach;
        return p.some((q, i) => i > 0 && segDist(x, y, p[i - 1], q) <= reach);
      case 'line':
      case 'arrow':
        return (
          segDist(x, y, p[0], p[1]) <= reach + (a.kind === 'arrow' ? sw * 2 : 0)
        );
      case 'rect': {
        const x0 = Math.min(p[0][0], p[1][0]);
        const x1 = Math.max(p[0][0], p[1][0]);
        const y0 = Math.min(p[0][1], p[1][1]);
        const y1 = Math.max(p[0][1], p[1][1]);
        const inOuter =
          x >= x0 - reach &&
          x <= x1 + reach &&
          y >= y0 - reach &&
          y <= y1 + reach;
        if (!inOuter) return false;
        if (a.fill) return true;
        return !(
          x > x0 + reach &&
          x < x1 - reach &&
          y > y0 + reach &&
          y < y1 - reach
        );
      }
      case 'ellipse': {
        const rx = Math.abs(p[1][0] - p[0][0]) / 2;
        const ry = Math.abs(p[1][1] - p[0][1]) / 2;
        if (rx < 0.01 || ry < 0.01) return false;
        const d = Math.hypot(
          (x - (p[0][0] + p[1][0]) / 2) / rx,
          (y - (p[0][1] + p[1][1]) / 2) / ry,
        );
        const r = Math.min(rx, ry);
        return a.fill ? d <= 1 + reach / r : Math.abs(d - 1) * r <= reach;
      }
      default:
        return (
          x >= box.x0 - tol &&
          x <= box.x1 + tol &&
          y >= box.y0 - tol &&
          y <= box.y1 + tol
        );
    }
  }

  function drawAnno(ctx: CanvasRenderingContext2D, g: AnnoGeom) {
    const a = g.a;
    if (isRegion(a)) return; // painted into the photo layer instead
    ctx.save();
    ctx.lineCap = 'round';
    ctx.lineJoin = 'round';
    if (a.kind === 'text') {
      ctx.font = `${a.bold ? '700 ' : ''}${g.sw}px ${ANNO_FONT}`;
      ctx.textAlign = 'left';
      ctx.textBaseline = 'alphabetic';
      for (const ln of g.lines) {
        if (a.outline) {
          ctx.lineWidth = g.sw * 0.14;
          ctx.strokeStyle = outlineColor(a.color);
          ctx.strokeText(ln.s, ln.x, ln.y);
        }
        ctx.fillStyle = a.color;
        ctx.fillText(ln.s, ln.x, ln.y);
      }
    } else {
      ctx.strokeStyle = a.color;
      ctx.fillStyle = a.color;
      ctx.lineWidth = g.sw;
      if (g.fill) {
        ctx.globalAlpha = a.fill === 1 ? 0.3 : 1;
        ctx.fill(new Path2D(g.fill));
        ctx.globalAlpha = 1;
      }
      if (g.stroke) ctx.stroke(new Path2D(g.stroke));
      if (g.head) ctx.fill(new Path2D(g.head));
    }
    ctx.restore();
  }

  // ── Export / download ──────────────────────────────────────────────────────
  function loadCorsImage(src: string): Promise<HTMLImageElement> {
    return new Promise((resolve, reject) => {
      const im = new Image();
      im.crossOrigin = 'anonymous';
      im.onload = () => resolve(im);
      im.onerror = () => reject(new Error('Image failed to load'));
      im.src = src;
    });
  }

  /** Runs `run` with a ctx.filter string; the SVG filter it points at exists only for the call. */
  function withFilter<T>(
    e: EditState,
    basis: number,
    run: (filter: string) => T,
  ): T {
    if (!fxActive(e)) return run(editToFilter(e, null));
    const id = `vr-x-${Math.random().toString(36).slice(2)}`;
    const host = document.createElement('div');
    host.setAttribute('aria-hidden', 'true');
    host.style.cssText =
      'position:fixed;left:-9999px;top:0;width:0;height:0;overflow:hidden';
    host.innerHTML = `<svg width="0" height="0"><defs><filter id="${id}" ${FX_ATTRS}>${fxPrimitives(e, basis)}</filter></defs></svg>`;
    document.body.appendChild(host);
    try {
      return run(editToFilter(e, id));
    } finally {
      host.remove();
    }
  }

  // ── Blur / pixelate brush ──────────────────────────────────────────────────
  // The strokes are painted into the photo layer (before colour filters, vignette
  // and markup), identically for the live preview and for export.
  interface PxRect {
    sx: number;
    sy: number;
    sw: number;
    sh: number;
  }
  interface RegionCtx {
    base: HTMLCanvasElement; // the clean, cropped photo at layer resolution
    cache: Map<string, HTMLCanvasElement>; // blurred / pixelated copies of `base`
  }
  const newCanvas = (w: number, h: number) => {
    const c = document.createElement('canvas');
    c.width = Math.max(1, Math.round(w));
    c.height = Math.max(1, Math.round(h));
    return c;
  };
  const blurSigma = (amount: number, short: number) =>
    short * (0.0015 + 0.025 * (amount / 100));
  const pixelBlock = (amount: number, short: number) =>
    Math.max(3, short * (0.004 + 0.04 * (amount / 100)));

  function regionSource(
    rc: RegionCtx,
    a: Anno,
    k: number,
    short: number,
  ): HTMLCanvasElement {
    const key = `${a.kind}:${a.amount}`;
    const hit = rc.cache.get(key);
    if (hit) return hit;
    const { base } = rc;
    const W = base.width;
    const H = base.height;
    const out = newCanvas(W, H);
    const octx = out.getContext('2d')!;
    if (a.kind === 'blur') {
      const sigma = Math.max(0.5, blurSigma(a.amount, short) * k);
      const p = Math.ceil(sigma * 3);
      // Pad with replicated edge pixels so the blur doesn't fade to transparent at the borders.
      const pad = newCanvas(W + p * 2, H + p * 2);
      const pc = pad.getContext('2d')!;
      pc.drawImage(base, p, p);
      pc.drawImage(pad, p, p, 1, H, 0, p, p, H);
      pc.drawImage(pad, p + W - 1, p, 1, H, p + W, p, p, H);
      pc.drawImage(pad, 0, p, W + p * 2, 1, 0, 0, W + p * 2, p);
      pc.drawImage(pad, 0, p + H - 1, W + p * 2, 1, 0, p + H, W + p * 2, p);
      octx.filter = `blur(${sigma.toFixed(2)}px)`;
      octx.drawImage(pad, -p, -p);
      octx.filter = 'none';
    } else {
      const b = Math.max(2, pixelBlock(a.amount, short) * k);
      const small = newCanvas(Math.ceil(W / b), Math.ceil(H / b));
      const sc = small.getContext('2d')!;
      sc.imageSmoothingQuality = 'high';
      sc.drawImage(base, 0, 0, W, H, 0, 0, W / b, H / b);
      octx.imageSmoothingEnabled = false;
      octx.drawImage(
        small,
        0,
        0,
        small.width,
        small.height,
        0,
        0,
        small.width * b,
        small.height * b,
      );
    }
    rc.cache.set(key, out);
    if (rc.cache.size > 3)
      rc.cache.delete(rc.cache.keys().next().value as string);
    return out;
  }

  let regionScratch: HTMLCanvasElement | null = null;
  /** Paints the given blur / pixelate strokes onto `ctx` (which already holds `rc.base`). */
  function paintRegions(
    ctx: CanvasRenderingContext2D,
    rc: RegionCtx,
    annos: Anno[],
    r: PxRect,
    NW: number,
    NH: number,
  ) {
    const W = rc.base.width;
    const H = rc.base.height;
    const kx = W / r.sw;
    const ky = H / r.sh;
    const short = Math.min(NW, NH);
    // Sources first: they read the clean base, which painting then modifies.
    const sources = annos.map((a) => regionSource(rc, a, kx, short));
    annos.forEach((a, i) => {
      const g = annoGeom(a, NW, NH);
      if (!g.stroke) return;
      const feather = ((g.sw * 0.3 * a.soft) / 100) * kx; // gaussian sigma, layer px
      const pad = Math.ceil(feather * 3) + 2;
      const bx0 = clamp(Math.floor((g.box.x0 - r.sx) * kx - pad), 0, W);
      const by0 = clamp(Math.floor((g.box.y0 - r.sy) * ky - pad), 0, H);
      const bx1 = clamp(Math.ceil((g.box.x1 - r.sx) * kx + pad), 0, W);
      const by1 = clamp(Math.ceil((g.box.y1 - r.sy) * ky + pad), 0, H);
      const bw = bx1 - bx0;
      const bh = by1 - by0;
      if (bw < 1 || bh < 1) return;
      if (
        !regionScratch ||
        regionScratch.width < bw ||
        regionScratch.height < bh
      ) {
        regionScratch = newCanvas(
          Math.max(bw, regionScratch?.width ?? 0),
          Math.max(bh, regionScratch?.height ?? 0),
        );
      }
      const sctx = regionScratch.getContext('2d')!;
      sctx.setTransform(1, 0, 0, 1, 0, 0);
      sctx.globalCompositeOperation = 'source-over';
      sctx.clearRect(0, 0, bw, bh);
      // 1) the brush mask (feathered)…
      sctx.save();
      sctx.beginPath();
      sctx.rect(0, 0, bw, bh);
      sctx.clip();
      sctx.filter = feather > 0.4 ? `blur(${feather.toFixed(2)}px)` : 'none';
      sctx.translate(-bx0, -by0);
      sctx.scale(kx, ky);
      sctx.translate(-r.sx, -r.sy);
      sctx.strokeStyle = '#000';
      sctx.lineWidth = g.sw;
      sctx.lineCap = 'round';
      sctx.lineJoin = 'round';
      sctx.stroke(new Path2D(g.stroke));
      sctx.restore();
      // 2) …filled with the blurred / pixelated photo.
      sctx.globalCompositeOperation = 'source-in';
      sctx.drawImage(sources[i], bx0, by0, bw, bh, 0, 0, bw, bh);
      sctx.globalCompositeOperation = 'source-over';
      ctx.drawImage(regionScratch, 0, 0, bw, bh, bx0, by0, bw, bh);
    });
  }

  /** The cropped photo at (w × h) with all blur / pixelate strokes applied. */
  function regionPhoto(
    image: HTMLImageElement,
    r: PxRect,
    w: number,
    h: number,
    annos: Anno[],
  ): HTMLCanvasElement {
    const cv = newCanvas(w, h);
    const ctx = cv.getContext('2d')!;
    ctx.imageSmoothingQuality = 'high';
    ctx.drawImage(image, r.sx, r.sy, r.sw, r.sh, 0, 0, cv.width, cv.height);
    paintRegions(
      ctx,
      { base: cv, cache: new Map() },
      annos,
      r,
      image.naturalWidth,
      image.naturalHeight,
    );
    return cv;
  }

  interface DrawOpts {
    scale?: number; // output size relative to the (cropped) source pixels
    maxSide?: number; // …or: fit the long side into this many pixels
    marks?: boolean; // draw markup
    opaque?: boolean; // paint white underneath (JPEG)
    quiet?: boolean; // no toast when ctx.filter is missing
  }
  function drawEdited(
    image: HTMLImageElement,
    ed: EditState,
    o: DrawOpts = {},
  ): HTMLCanvasElement {
    const NW = image.naturalWidth;
    const NH = image.naturalHeight;
    const { sx, sy, sw, sh } = cropPixels(
      ed.crop ?? { x: 0, y: 0, w: 100, h: 100 },
      NW,
      NH,
    );
    let k = o.scale ?? 1;
    if (o.maxSide) k = Math.min(1, o.maxSide / Math.max(sw, sh));
    const dw = Math.max(1, Math.round(sw * k));
    const dh = Math.max(1, Math.round(sh * k));
    const swapped = ed.rotation === 90 || ed.rotation === 270;
    const outW = swapped ? dh : dw;
    const outH = swapped ? dw : dh;

    const canvas = document.createElement('canvas');
    canvas.width = outW;
    canvas.height = outH;
    const ctx = canvas.getContext('2d');
    if (!ctx) throw new Error('Canvas unavailable');
    ctx.imageSmoothingQuality = 'high';

    if (o.opaque) {
      ctx.fillStyle = '#fff';
      ctx.fillRect(0, 0, outW, outH);
    }
    // Rotate / flip / (crop → output box) mapping, shared by photo and markup.
    const place = () => {
      ctx.translate(outW / 2, outH / 2);
      ctx.rotate((ed.rotation * Math.PI) / 180);
      ctx.scale(ed.flipH ? -1 : 1, ed.flipV ? -1 : 1);
    };
    const regions = ed.annotations.filter(isRegion);
    const photo: CanvasImageSource = regions.length
      ? regionPhoto(image, { sx, sy, sw, sh }, dw, dh, regions)
      : image;
    withFilter(ed, Math.max(dw, dh), (filter) => {
      if (filter !== 'none' && !('filter' in ctx) && !o.quiet) {
        showToast("This browser can't bake colour filters into exports");
      }
      ctx.filter = filter;
      ctx.save();
      place();
      if (regions.length) ctx.drawImage(photo, -dw / 2, -dh / 2, dw, dh);
      else ctx.drawImage(image, sx, sy, sw, sh, -dw / 2, -dh / 2, dw, dh);
      ctx.restore();
      ctx.filter = 'none';
    });

    const tc = tempColor(ed.temperature, ed.tint);
    if (tc) {
      ctx.globalCompositeOperation = 'multiply';
      ctx.fillStyle = tc;
      ctx.fillRect(0, 0, outW, outH);
      ctx.globalCompositeOperation = 'source-over';
    }
    if (ed.vignette > 0) {
      ctx.save();
      ctx.translate(outW / 2, outH / 2);
      ctx.scale((outW / 2) * Math.SQRT2, (outH / 2) * Math.SQRT2);
      const g = ctx.createRadialGradient(0, 0, 0, 0, 0, 1);
      g.addColorStop(0, 'rgba(0,0,0,0)');
      g.addColorStop(VIGNETTE_START / 100, 'rgba(0,0,0,0)');
      g.addColorStop(1, `rgba(0,0,0,${vignetteAlpha(ed.vignette)})`);
      ctx.fillStyle = g;
      ctx.fillRect(-1, -1, 2, 2);
      ctx.restore();
    }
    if (o.marks !== false && ed.annotations.length) {
      ctx.save();
      place();
      ctx.translate(-dw / 2, -dh / 2);
      ctx.scale(dw / sw, dh / sh);
      ctx.translate(-sx, -sy);
      for (const a of ed.annotations) drawAnno(ctx, annoGeom(a, NW, NH));
      ctx.restore();
    }
    return canvas;
  }

  async function renderEdited(
    img: ImageFile,
    ed: EditState,
    mime: string,
    opts: { scale?: number; quality?: number } = {},
  ): Promise<Blob> {
    const image = await loadCorsImage(img.src);
    const canvas = drawEdited(image, ed, {
      scale: opts.scale,
      marks: true,
      opaque: mime === 'image/jpeg',
    });
    return new Promise((resolve, reject) =>
      canvas.toBlob(
        (b) => (b ? resolve(b) : reject(new Error('Encoding failed'))),
        mime,
        opts.quality ?? 0.92,
      ),
    );
  }

  function saveBlob(blob: Blob, filename: string) {
    const url = URL.createObjectURL(blob);
    const a = document.createElement('a');
    a.href = url;
    a.download = filename;
    document.body.appendChild(a);
    a.click();
    a.remove();
    setTimeout(() => URL.revokeObjectURL(url), 4000);
  }

  async function download(
    img: ImageFile,
    e: Event | undefined = undefined,
    liveEdit: EditState | undefined = undefined,
  ) {
    e?.stopPropagation();
    if (exporting) return;
    const ed = liveEdit ?? getEdit(img.src);
    if (!isEdited(ed) && exportScale === 100) {
      try {
        saveBlob(await fetch(img.src).then((r) => r.blob()), img.name);
      } catch {
        window.open(img.src, '_blank');
      }
      return;
    }
    exporting = true;
    try {
      const t = EXPORT_TYPES[exportFormat];
      const blob = await renderEdited(img, ed, t.mime, {
        scale: exportScale / 100,
        quality: exportQuality / 100,
      });
      const base = img.name.replace(/\.\w+$/, '');
      saveBlob(blob, `${base}_edited.${t.ext}`);
    } catch (err) {
      showToast(
        `Export failed: ${err instanceof Error ? err.message : 'unknown error'}`,
      );
    } finally {
      exporting = false;
    }
  }

  async function copyImage(img: ImageFile, ed: EditState) {
    if (exporting) return;
    exporting = true;
    try {
      if (!navigator.clipboard || typeof ClipboardItem === 'undefined')
        throw new Error('clipboard not available here');
      const blob = await renderEdited(img, ed, 'image/png', {
        scale: exportScale / 100,
      });
      await navigator.clipboard.write([
        new ClipboardItem({ 'image/png': blob }),
      ]);
      showToast('Copied to clipboard');
    } catch (err) {
      showToast(
        `Copy failed: ${err instanceof Error ? err.message : 'unknown error'}`,
      );
    } finally {
      exporting = false;
    }
  }

  // ── Data fetching ──────────────────────────────────────────────────────────
  let inflight: Promise<void> | null = null;

  async function fetchPage() {
    loadingMore = true;
    try {
      const res = await fetch(`/images?page=${page}`);
      if (!res.ok) throw new Error();
      const json = await res.json();
      const raw: (string | { src: string; id?: string })[] = json.files ?? [];
      const total: number = json.total ?? Infinity;
      const known = new Set(images.map((i) => i.src));
      const next: ImageFile[] = [];
      for (const r of raw) {
        const { src, id } = parseApiItem(r);
        if (known.has(src)) continue; // overlapping pages must not duplicate keys
        known.add(src);
        next.push({ src, thumb: toThumb(src), id, ...parseFilename(src) });
      }
      for (const img of next) loadStates[img.src] = 'loading';
      images = [...images, ...next];
      hasMore = images.length < total && next.length > 0;
      page++;
    } catch {
      hasMore = false;
    } finally {
      loadingMore = false;
    }
  }
  function loadMore(): Promise<void> {
    if (!hasMore) return Promise.resolve();
    inflight ??= fetchPage().finally(() => {
      inflight = null;
      // IntersectionObserver only fires on *changes*: if the new page didn't
      // push the sentinel out of view, keep loading.
      tick().then(() => {
        if (
          hasMore &&
          sentinel &&
          sentinel.getBoundingClientRect().top < window.innerHeight + 400
        ) {
          loadMore();
        }
      });
    });
    return inflight;
  }
  async function reloadGallery() {
    if (inflight) await inflight.catch(() => {});
    images = [];
    loadStates = {};
    page = 1;
    hasMore = true;
    window.scrollTo({ top: 0 });
    await loadMore();
  }

  onMount(() => {
    allEdits = loadAllLocal();
    loadMore();
    return () => {
      clearTimeout(debounceTimer);
      clearTimeout(syncReset);
      clearTimeout(saveTimer);
      clearTimeout(toastTimer);
      clearTimeout(animTimer);
      cancelAnimationFrame(zoomRaf);
    };
  });

  $effect(() => {
    if (!sentinel) return;
    const obs = new IntersectionObserver(
      (entries) => {
        if (entries[0].isIntersecting) loadMore();
      },
      { rootMargin: '400px' },
    );
    obs.observe(sentinel);
    return () => obs.disconnect();
  });

  // ── Auto-sync query ────────────────────────────────────────────────────────
  let debounceTimer: ReturnType<typeof setTimeout>;
  let syncReset: ReturnType<typeof setTimeout>;
  let syncSeq = 0;
  function scheduleSync(value: string) {
    const seq = ++syncSeq;
    syncStatus = 'syncing';
    clearTimeout(debounceTimer);
    clearTimeout(syncReset);
    debounceTimer = setTimeout(async () => {
      let ok = false;
      try {
        const r = await fetch('/copy', {
          method: 'POST',
          body: JSON.stringify({ query: value }),
          headers: { 'content-type': 'application/json' },
        });
        ok = r.ok;
      } catch {
        ok = false;
      }
      if (seq !== syncSeq) return; // a newer edit superseded this one
      syncStatus = ok ? 'done' : 'error';
      syncReset = setTimeout(() => (syncStatus = 'idle'), 2000);
    }, 500);
  }
  function handleInput(e: Event) {
    const v = (e.currentTarget as HTMLTextAreaElement).value;
    query = v;
    scheduleSync(v);
  }
  function clearQuery() {
    query = '';
    scheduleSync('');
  }

  // ── Thumbnail load state ───────────────────────────────────────────────────
  const thumbFallback = new Set<string>();
  function onLoad(src: string) {
    loadStates[src] = 'loaded';
  }

  // ── Edited thumbnails (CSS only: rotate / flip / crop / colour / vignette) ──
  const thumbDims = new SvelteMap<string, { w: number; h: number }>();
  const CELL_ASPECT = 16 / 10;
  /** Styles that show a saved edit on a grid thumbnail without rendering anything. */
  function thumbInfo(img: ImageFile) {
    const raw = allEdits[img.src];
    const plain = {
      box: 'inset:0;',
      photo: 'inset:0;',
      pic: 'width:100%;height:100%;object-fit:cover;',
      temp: null as string | null,
      vig: null as string | null,
    };
    if (!raw || !isEdited(raw)) return plain;
    const e = normalize(raw);
    const d = thumbDims.get(img.src);
    const out = {
      ...plain,
      pic: `${plain.pic}filter:${editToFilter(e, null)};`,
      temp: tempColor(e.temperature, e.tint),
      vig: vignetteBg(e.vignette),
    };
    if (!(e.rotation !== 0 || e.flipH || e.flipV || e.crop) || !d) return out;
    const c = e.crop ?? { x: 0, y: 0, w: 100, h: 100 };
    const cw = (c.w / 100) * d.w;
    const ch = (c.h / 100) * d.h;
    const quarter = e.rotation === 90 || e.rotation === 270;
    const rw = quarter ? ch : cw; // size after rotation
    const rh = quarter ? cw : ch;
    const a = rw / rh;
    const bw = a >= CELL_ASPECT ? (a / CELL_ASPECT) * 100 : 100; // "cover" the 16:10 cell
    const bh = a >= CELL_ASPECT ? 100 : (CELL_ASPECT / a) * 100;
    out.box = `left:50%;top:50%;width:${bw.toFixed(3)}%;height:${bh.toFixed(3)}%;translate:-50% -50%;`;
    const iw = quarter ? (cw / ch) * 100 : 100;
    const ih = quarter ? (ch / cw) * 100 : 100;
    out.photo = `left:50%;top:50%;width:${iw.toFixed(3)}%;height:${ih.toFixed(3)}%;transform:translate(-50%,-50%) rotate(${e.rotation}deg) scale(${e.flipH ? -1 : 1},${e.flipV ? -1 : 1});`;
    out.pic = `width:${((100 * 100) / c.w).toFixed(3)}%;height:${((100 * 100) / c.h).toFixed(3)}%;left:${((-c.x / c.w) * 100).toFixed(3)}%;top:${((-c.y / c.h) * 100).toFixed(3)}%;object-fit:fill;filter:${editToFilter(e, null)};`;
    return out;
  }
  function onError(src: string) {
    loadStates[src] = 'error';
  }
  /** Thumbnail failed → try the full image once, then give up (no loop). */
  function onThumbError(e: Event, img: ImageFile) {
    const el = e.currentTarget as HTMLImageElement;
    if (!thumbFallback.has(img.src) && img.thumb !== img.src) {
      thumbFallback.add(img.src);
      el.src = img.src;
    } else {
      onError(img.src);
    }
  }

  // ══════════════════════════════ UPLOAD ═════════════════════════════════════
  let uploadOpen = $state(false);
  let uploads = $state<UploadItem[]>([]);
  let uploading = $state(false);
  let dragDepth = $state(0);
  let fileInput = $state<HTMLInputElement>();
  let uploadSeq = 0;

  const pad = (n: number, l = 2) => String(n).padStart(l, '0');

  /** VRChat-style name — the gallery parses date + resolution out of it. */
  function autoName(ts: number, w: number, h: number): string {
    const d = new Date(ts);
    const stamp = `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}_${pad(d.getHours())}-${pad(d.getMinutes())}-${pad(d.getSeconds())}.${pad(d.getMilliseconds(), 3)}`;
    return `VRChat_${stamp}${w && h ? `_${w}x${h}` : ''}`;
  }
  function fmtSize(n: number): string {
    return n >= 1 << 20
      ? `${(n / (1 << 20)).toFixed(1)} MB`
      : `${Math.max(1, Math.round(n / 1024))} KB`;
  }
  function cleanName(s: string): string {
    return s
      .trim()
      .replace(/\.(png|jpe?g|webp|gif)$/i, '')
      .replace(/[^A-Za-z0-9._()-]+/g, '_') // whitespace & anything URL-unfriendly → "_"
      .replace(/^[._-]+|[._-]+$/g, '')
      .slice(0, 120);
  }
  function uniqueName(base: string, ext: string, skipId = -1): string {
    const taken = new Set(
      uploads
        .filter((u) => u.id !== skipId)
        .map((u) => `${u.name}.${u.ext}`.toLowerCase()),
    );
    let n = base;
    for (let i = 2; taken.has(`${n}.${ext}`.toLowerCase()); i++)
      n = `${base}_${i}`;
    return n;
  }
  async function readDims(file: File): Promise<{ w: number; h: number }> {
    try {
      const bmp = await createImageBitmap(file);
      const r = { w: bmp.width, h: bmp.height };
      bmp.close();
      return r;
    } catch {
      return { w: 0, h: 0 };
    }
  }

  async function addFiles(list: File[]) {
    const rejected: string[] = [];
    for (const f of list) {
      const ext = UPLOAD_TYPES[f.type];
      if (!ext) {
        rejected.push(`${f.name || 'file'}: unsupported type`);
        continue;
      }
      if (f.size > MAX_UPLOAD) {
        rejected.push(`${f.name}: over ${MAX_UPLOAD >> 20} MB`);
        continue;
      }
      const { w, h } = await readDims(f);
      uploads = [
        ...uploads,
        {
          id: ++uploadSeq,
          file: f,
          preview: URL.createObjectURL(f),
          name: uniqueName(autoName(f.lastModified || Date.now(), w, h), ext),
          ext,
          width: w,
          height: h,
          status: 'queued',
          progress: 0,
          error: '',
        },
      ];
      uploadOpen = true;
    }
    if (rejected.length) showToast(`Skipped ${rejected.join(' · ')}`, 5000);
  }

  function regenerateName(item: UploadItem) {
    item.name = uniqueName(
      autoName(item.file.lastModified || Date.now(), item.width, item.height),
      item.ext,
      item.id,
    );
  }
  function removeUpload(id: number) {
    if (uploading) return;
    const it = uploads.find((u) => u.id === id);
    if (it) URL.revokeObjectURL(it.preview);
    uploads = uploads.filter((u) => u.id !== id);
    if (!uploads.length) uploadOpen = false;
  }
  function closeUpload() {
    if (uploading) return;
    for (const u of uploads) URL.revokeObjectURL(u.preview);
    uploads = [];
    uploadOpen = false;
  }
  function nameProblem(item: UploadItem): string {
    if (!cleanName(item.name)) return 'Name required';
    const full = `${cleanName(item.name)}.${item.ext}`.toLowerCase();
    const dup = uploads.some(
      (u) =>
        u.id !== item.id &&
        `${cleanName(u.name)}.${u.ext}`.toLowerCase() === full,
    );
    return dup ? 'Duplicate name' : '';
  }
  let uploadBlocked = $derived(
    uploads.length === 0 ||
      uploads.some((u) => u.status !== 'done' && nameProblem(u) !== '') ||
      uploads.every((u) => u.status === 'done'),
  );
  let pendingUploads = $derived(
    uploads.filter((u) => u.status !== 'done').length,
  );

  function uploadOne(item: UploadItem): Promise<void> {
    return new Promise((resolve, reject) => {
      const xhr = new XMLHttpRequest();
      xhr.open('POST', '/images');
      xhr.upload.onprogress = (e) => {
        if (e.lengthComputable) item.progress = e.loaded / e.total;
      };
      xhr.onload = () => {
        if (xhr.status >= 200 && xhr.status < 300) return resolve();
        let msg = `Server returned ${xhr.status}`;
        try {
          const j = JSON.parse(xhr.responseText);
          msg = j.error ?? j.message ?? j.msg ?? msg;
        } catch {
          if (xhr.responseText) msg = xhr.responseText.slice(0, 120);
        }
        reject(new Error(typeof msg === 'string' ? msg : JSON.stringify(msg)));
      };
      xhr.onerror = () => reject(new Error('Network error'));
      xhr.onabort = () => reject(new Error('Upload cancelled'));
      const fd = new FormData();
      fd.append('file', item.file, item.file.name);
      fd.append('name', cleanName(item.name)); // extension is added by the server
      xhr.send(fd);
    });
  }

  async function startUpload() {
    if (uploading || uploadBlocked) return;
    uploading = true;
    let ok = 0;
    for (const item of uploads) {
      if (item.status === 'done') continue;
      item.status = 'uploading';
      item.progress = 0;
      item.error = '';
      try {
        await uploadOne(item);
        item.status = 'done';
        item.progress = 1;
        ok++;
      } catch (err) {
        item.status = 'error';
        item.error = err instanceof Error ? err.message : 'Upload failed';
      }
    }
    uploading = false;
    if (ok > 0) await reloadGallery();
    const failed = uploads.filter((u) => u.status === 'error').length;
    if (failed === 0) {
      closeUpload();
      showToast(`Uploaded ${ok} image${ok === 1 ? '' : 's'}`);
    } else {
      showToast(`${ok} uploaded, ${failed} failed — fix and retry`, 5000);
    }
  }

  const hasFiles = (e: DragEvent) =>
    Array.from(e.dataTransfer?.types ?? []).includes('Files');
  function onDragEnter(e: DragEvent) {
    if (editorOpen || !hasFiles(e)) return;
    e.preventDefault();
    dragDepth++;
  }
  function onDragOver(e: DragEvent) {
    if (editorOpen || !hasFiles(e)) return;
    e.preventDefault();
    if (e.dataTransfer) e.dataTransfer.dropEffect = 'copy';
  }
  function onDragLeave(e: DragEvent) {
    if (editorOpen || !hasFiles(e)) return;
    dragDepth = Math.max(0, dragDepth - 1);
  }
  function onDrop(e: DragEvent) {
    if (editorOpen || !hasFiles(e)) return;
    e.preventDefault();
    dragDepth = 0;
    if (e.dataTransfer?.files.length)
      addFiles(Array.from(e.dataTransfer.files));
  }
  function onPaste(e: ClipboardEvent) {
    if (editorOpen) return;
    const files = Array.from(e.clipboardData?.files ?? []).filter((f) =>
      f.type.startsWith('image/'),
    );
    if (!files.length) return;
    e.preventDefault();
    addFiles(files);
  }

  // ══════════════════════════════ EDITOR ═════════════════════════════════════
  let editorOpen = $state(false);
  let editorImage = $state<ImageFile | null>(null);
  let edit = $state.raw<EditState>(snap(DEFAULT_EDIT));
  let sidebarOpen = $state(true);
  let showOriginal = $state(false); // hold "compare" to peek at the untouched image
  let loadError = $state(false);
  let fullImage = $state.raw<HTMLImageElement | null>(null);
  let natSize = $state<{ w: number; h: number } | null>(null);
  let openToken = 0;
  let cropMode = $state(false);
  let view = $state({ zoom: 1, panX: 0, panY: 0 });

  // Sidebar tab, markup tool state, histogram
  type Tab = 'adjust' | 'tone' | 'effects' | 'markup';
  const TABS: { id: Tab; label: string }[] = [
    { id: 'adjust', label: 'Adjust' },
    { id: 'tone', label: 'Tone' },
    { id: 'effects', label: 'Effects' },
    { id: 'markup', label: 'Markup' },
  ];
  type MarkTool =
    | 'select'
    | 'brush'
    | 'line'
    | 'arrow'
    | 'rect'
    | 'ellipse'
    | 'text'
    | 'blur'
    | 'pixel';
  let tab = $state<Tab>('adjust');
  let markTool = $state<MarkTool>('brush');
  let markStyle = $state({
    color: '#ff3b30',
    stroke: 1,
    textSize: 5,
    regionSize: 6, // blur / pixelate brush diameter (% of the short side)
    amount: 50,
    soft: 40,
    fill: 0 as 0 | 1 | 2,
    bold: true,
    outline: true,
  });
  let selectedId = $state<number | null>(null);
  let draft = $state.raw<Anno | null>(null);
  let spaceDown = $state(false);
  let textInput = $state<HTMLTextAreaElement>();
  let curveChan = $state<CurveChan>('rgb');
  let curveEl = $state<SVGSVGElement>();
  let fxFilterEl = $state<SVGFilterElement>();
  let fxLiteEl = $state<SVGFilterElement>();
  // Sharpen / clarity / blur / grain are expensive to re-rasterise on every zoom or pan frame:
  // while the view is moving only the (cheap) tone part runs, the full filter returns when it settles.
  let moving = $state(false);
  let movingTimer: ReturnType<typeof setTimeout> | undefined;
  $effect(() => {
    view.zoom;
    view.panX;
    view.panY;
    moving = true;
    clearTimeout(movingTimer);
    movingTimer = setTimeout(() => (moving = false), 160);
  });
  interface Hist {
    r: number[];
    g: number[];
    b: number[];
    l: number[];
  }
  let histIn = $state.raw<Hist | null>(null);
  let histOut = $state.raw<Hist | null>(null);

  // Cumulative display angle: lets 270° → 0° spin forward instead of rewinding.
  let spin = $state(0);
  let animateXform = $state(false);
  let animTimer: ReturnType<typeof setTimeout>;
  function animate() {
    animateXform = true;
    clearTimeout(animTimer);
    animTimer = setTimeout(() => (animateXform = false), 320);
  }
  function syncSpin() {
    let d = mod(edit.rotation - spin, 360);
    if (d > 180) d -= 360;
    spin += d;
  }

  // ── History (undo / redo) ──────────────────────────────────────────────────
  let undoStack = $state.raw<EditState[]>([]);
  let redoStack = $state.raw<EditState[]>([]);
  let lastKey: string | null = null;
  let lastAt = 0;

  /** Apply a change. Calls sharing a coalesce key within 800 ms (a slider drag) form one undo step. */
  function update(
    patch: Partial<EditState>,
    coalesceKey: string | null = null,
  ) {
    const now = performance.now();
    const merge =
      coalesceKey !== null && coalesceKey === lastKey && now - lastAt < 800;
    if (!merge) {
      undoStack = [...undoStack.slice(-99), snap(edit)];
      redoStack = [];
    }
    lastKey = coalesceKey;
    lastAt = now;
    edit = { ...edit, ...patch };
    scheduleSave();
  }
  function applyHistory(e: EditState) {
    lastKey = null;
    edit = snap(e);
    syncSpin();
    animate();
    scheduleSave();
  }
  function undo() {
    if (cropMode || !undoStack.length) return;
    const prev = undoStack[undoStack.length - 1];
    undoStack = undoStack.slice(0, -1);
    redoStack = [...redoStack, snap(edit)];
    applyHistory(prev);
  }
  function redo() {
    if (cropMode || !redoStack.length) return;
    const next = redoStack[redoStack.length - 1];
    redoStack = redoStack.slice(0, -1);
    undoStack = [...undoStack, snap(edit)];
    applyHistory(next);
  }
  let canUndo = $derived(undoStack.length > 0 && !cropMode);
  let canRedo = $derived(redoStack.length > 0 && !cropMode);

  // ── Auto-save (debounced; flushed when switching image / closing) ─────────
  let saveTimer: ReturnType<typeof setTimeout>;
  let pendingSave: { img: ImageFile; e: EditState } | null = null;
  let saveLabel = $state('');
  let saveLabelTimer: ReturnType<typeof setTimeout>;

  function scheduleSave() {
    if (!editorImage) return;
    pendingSave = { img: editorImage, e: snap(edit) };
    saveLabel = 'saving…';
    clearTimeout(saveTimer);
    saveTimer = setTimeout(flushSave, 600);
  }
  function flushSave() {
    clearTimeout(saveTimer);
    if (!pendingSave) return;
    const { img, e } = pendingSave;
    pendingSave = null;
    cacheEdit(img.src, e);
    saveRemote(img.id, e);
    saveLabel = 'saved';
    clearTimeout(saveLabelTimer);
    saveLabelTimer = setTimeout(() => (saveLabel = ''), 1500);
  }

  // ── Derived layout ─────────────────────────────────────────────────────────
  let stageEl = $state<HTMLDivElement>();
  let stageW = $state(0);
  let stageH = $state(0);

  // "Compare" renders the untouched image through the exact same pipeline.
  let viewEdit = $derived<EditState>(showOriginal ? DEFAULT_EDIT : edit);
  let viewSpin = $derived(showOriginal ? 0 : spin);
  let heavyFx = $derived(
    viewEdit.blur > 0 ||
      viewEdit.sharpen > 0 ||
      viewEdit.clarity > 0 ||
      viewEdit.grain > 0,
  );
  let calmFx = $derived(moving && heavyFx);
  let cropApplied = $derived(
    !cropMode && !showOriginal && edit.crop ? edit.crop : null,
  );
  let srcDims = $derived.by(() => {
    if (!natSize) return null;
    if (!cropApplied) return natSize;
    const r = cropPixels(cropApplied, natSize.w, natSize.h);
    return { w: r.sw, h: r.sh };
  });
  let quarter = $derived(viewEdit.rotation === 90 || viewEdit.rotation === 270);
  /**
   * Everything is sized in plain pixels (fit-to-stage); zoom/pan is one CSS
   * transform on a single wrapper, so a wheel tick never triggers layout.
   */
  let layout = $derived.by(() => {
    if (!srcDims || stageW < 10 || stageH < 10) return null;
    const rw = quarter ? srcDims.h : srcDims.w; // size after rotation
    const rh = quarter ? srcDims.w : srcDims.h;
    const s = Math.min(
      (stageW - STAGE_PAD * 2) / rw,
      (stageH - STAGE_PAD * 2) / rh,
    );
    const dispW = rw * s;
    const dispH = rh * s;
    return {
      dispW,
      dispH,
      imgW: quarter ? dispH : dispW,
      imgH: quarter ? dispW : dispH,
      scale: s,
    };
  });
  let boxStyle = $derived(
    layout
      ? `left:${(layout.dispW - layout.imgW) / 2}px;top:${(layout.dispH - layout.imgH) / 2}px;width:${layout.imgW}px;height:${layout.imgH}px;transform:rotate(${viewSpin}deg) scale(${viewEdit.flipH ? -1 : 1},${viewEdit.flipV ? -1 : 1});`
      : '',
  );
  let photoStyle = $derived(
    layout
      ? `${boxStyle}filter:${editToFilter(viewEdit, calmFx ? (toneActive(viewEdit) ? 'vr-fx-lite' : null) : 'vr-fx')};`
      : '',
  );
  /** Long side (px) the live filter runs on — keeps blur / sharpen radii proportional to the image. */
  let fxBasis = $derived(layout ? Math.max(layout.imgW, layout.imgH) : 1000);
  let tempCol = $derived(tempColor(viewEdit.temperature, viewEdit.tint));
  let vigBg = $derived(vignetteBg(viewEdit.vignette));
  // Markup is drawn in an SVG whose viewBox is the visible (cropped) part of the
  // natural image, inside the same rotated/flipped box as the photo.
  let markView = $derived.by(() => {
    if (!natSize) return null;
    return cropApplied
      ? cropPixels(cropApplied, natSize.w, natSize.h)
      : { sx: 0, sy: 0, sw: natSize.w, sh: natSize.h };
  });
  let annoList = $derived(
    showOriginal ? [] : draft ? [...edit.annotations, draft] : edit.annotations,
  );
  let annoGeoms = $derived(
    natSize ? annoList.map((a) => annoGeom(a, natSize!.w, natSize!.h)) : [],
  );
  let selAnno = $derived(
    selectedId === null
      ? null
      : (edit.annotations.find((a) => a.id === selectedId) ?? null),
  );
  let selGeom = $derived(
    selAnno && natSize && !showOriginal
      ? annoGeom(selAnno, natSize.w, natSize.h)
      : null,
  );
  let markupActive = $derived(
    editorOpen && sidebarOpen && tab === 'markup' && !cropMode,
  );
  let curSize = $derived(
    selAnno
      ? selAnno.size
      : markTool === 'text'
        ? markStyle.textSize
        : markTool === 'blur' || markTool === 'pixel'
          ? markStyle.regionSize
          : markStyle.stroke,
  );
  /** The tool (or selected layer) is a blur / pixelate brush. */
  let regionMode = $derived(
    selAnno ? isRegion(selAnno) : markTool === 'blur' || markTool === 'pixel',
  );
  let textMode = $derived(
    selAnno ? selAnno.kind === 'text' : markTool === 'text',
  );
  let sizeMax = $derived(textMode ? 20 : regionMode ? 25 : 8);
  let editorHasEdits = $derived(isEdited(edit));
  let zoomPct = $derived(
    layout
      ? Math.round(
          layout.scale * view.zoom * (window.devicePixelRatio || 1) * 100,
        )
      : 100,
  );

  // ── Navigation ─────────────────────────────────────────────────────────────
  let editorIndex = $derived(
    editorImage ? images.findIndex((i) => i.src === editorImage!.src) : -1,
  );
  let hasPrev = $derived(editorIndex > 0);
  let hasNext = $derived(
    editorIndex >= 0 && (editorIndex < images.length - 1 || hasMore),
  );
  let prefetched: HTMLImageElement[] = [];

  function prefetchNeighbours() {
    prefetched = [];
    const i = images.findIndex((x) => x.src === editorImage?.src);
    for (const j of [i + 1, i - 1, i + 2]) {
      const n = images[j];
      if (!n) continue;
      const el = new Image();
      el.src = n.src;
      prefetched.push(el);
    }
  }
  async function navigate(delta: number) {
    if (cropMode || editorIndex < 0) return;
    const target = editorIndex + delta;
    if (target >= images.length && hasMore) await loadMore();
    const img = images[target];
    if (img) openEditor(img);
  }

  // ── Editor open / close ────────────────────────────────────────────────────
  async function loadFull(img: ImageFile, token: number) {
    const el = new Image();
    el.decoding = 'async';
    el.src = img.src;
    try {
      await el.decode();
      if (!el.naturalWidth) throw new Error('empty');
    } catch {
      if (token === openToken) loadError = true;
      return;
    }
    if (token !== openToken) return;
    fullImage = el;
    natSize = { w: el.naturalWidth, h: el.naturalHeight };
  }

  async function openEditor(img: ImageFile) {
    (document.activeElement as HTMLElement | null)?.blur(); // don't leave focus on the gallery tile behind the editor
    flushSave();
    const token = ++openToken;
    editorImage = img;
    edit = getEdit(img.src);
    spin = edit.rotation;
    undoStack = [];
    redoStack = [];
    lastKey = null;
    saveLabel = '';
    cropMode = false;
    cropDraft = null;
    cropRatio = null;
    cropAction = 'none';
    showOriginal = false;
    selectedId = null;
    draft = null;
    markDrag = null;
    histIn = null;
    histOut = null;
    loadError = false;
    fullImage = null;
    natSize = null;
    resetView();
    editorOpen = true;
    prefetchNeighbours();
    loadFull(img, token);

    const remote = await loadRemote(img.id);
    if (token !== openToken || !remote) return;
    if (undoStack.length) return; // the user already changed something — theirs wins
    if (editKey(remote) !== editKey(edit)) {
      edit = remote;
      syncSpin();
    }
    cacheEdit(img.src, remote); // refresh local cache only — never POST back on open
  }
  function closeEditor() {
    flushSave();
    openToken++;
    editorOpen = false;
    editorImage = null;
    fullImage = null;
    natSize = null;
    cropMode = false;
    cropDraft = null;
    showOriginal = false;
    selectedId = null;
    draft = null;
    markDrag = null;
    stopZoomAnim();
  }

  $effect(() => {
    if (!editorOpen) return;
    document.body.style.overflow = 'hidden';
    return () => {
      document.body.style.overflow = '';
    };
  });

  // ── Transform ──────────────────────────────────────────────────────────────
  function rotate(deg: number) {
    if (cropMode) return;
    spin += deg;
    animate();
    update({ rotation: mod(spin, 360) });
  }
  function toggleFlipH() {
    if (cropMode) return;
    animate();
    update({ flipH: !edit.flipH });
  }
  function toggleFlipV() {
    if (cropMode) return;
    animate();
    update({ flipV: !edit.flipV });
  }
  function setAdj(key: NumKey, value: number, coalesce = true): number {
    // the levels black / white points may never cross
    if (key === 'lvlBlack') value = Math.min(value, edit.lvlWhite - 2);
    if (key === 'lvlWhite') value = Math.max(value, edit.lvlBlack + 2);
    update(
      { [key]: value } as Partial<EditState>,
      coalesce ? `adj:${key}` : null,
    );
    return value;
  }
  function presetEdit(p: (typeof PRESETS)[number]): EditState {
    return { ...DEFAULT_EDIT, ...p.values };
  }
  function applyPreset(p: (typeof PRESETS)[number]) {
    const base = Object.fromEntries(
      COLOR_KEYS.map((k) => [k, DEFAULT_EDIT[k]]),
    );
    update({ ...base, ...p.values } as Partial<EditState>);
  }
  function presetActive(p: (typeof PRESETS)[number]) {
    return COLOR_KEYS.every(
      (k) => edit[k] === (p.values[k] ?? DEFAULT_EDIT[k]),
    );
  }
  function resetAll() {
    if (cropMode) cancelCrop();
    if (!editorHasEdits) return;
    animate();
    update({ ...DEFAULT_EDIT, crop: null });
    syncSpin();
  }

  // ── View: smooth cursor-anchored zoom + pan ───────────────────────────────
  // View state is separate from the edit (never saved, never marks an image
  // "edited"). Wheel input only moves a *target*; a rAF loop eases toward it
  // while keeping the point under the cursor fixed. No CSS transitions are used
  // for zoom/pan, so successive wheel ticks never restart an animation.
  let frameEl = $state<HTMLDivElement>();
  let zoomTarget = 1;
  let zoomAnchor = { sx: 0, sy: 0, qx: 0, qy: 0 };
  let zoomGoalPan: { x: number; y: number } | null = null;
  let zoomRaf = 0;
  let zoomLast = 0;
  let panning = $state(false);

  function stopZoomAnim() {
    if (zoomRaf) cancelAnimationFrame(zoomRaf);
    zoomRaf = 0;
    zoomGoalPan = null;
    zoomTarget = view.zoom;
  }
  function resetView() {
    stopZoomAnim();
    view = { zoom: 1, panX: 0, panY: 0 };
    zoomTarget = 1;
  }
  function clampPan(px: number, py: number, z: number) {
    if (!layout) return { x: px, y: py };
    const mx = (layout.dispW * z + stageW) / 2 - 64; // keep ≥64px of image on screen
    const my = (layout.dispH * z + stageH) / 2 - 64;
    return { x: clamp(px, -mx, mx), y: clamp(py, -my, my) };
  }
  function stageCenter() {
    const r = stageEl!.getBoundingClientRect();
    return { cx: r.left + r.width / 2, cy: r.top + r.height / 2 };
  }
  /** Immediate zoom keeping stage-centre-relative point (sx, sy) fixed. */
  function zoomAt(nz: number, sx: number, sy: number) {
    nz = clamp(nz, ZOOM_MIN, ZOOM_MAX);
    const qx = (sx - view.panX) / view.zoom;
    const qy = (sy - view.panY) / view.zoom;
    const p = clampPan(sx - nz * qx, sy - nz * qy, nz);
    view = { zoom: nz, panX: p.x, panY: p.y };
  }
  function kickZoomAnim() {
    if (zoomRaf) return;
    zoomLast = performance.now();
    zoomRaf = requestAnimationFrame(zoomStep);
  }
  function zoomStep(t: number) {
    const dt = Math.min(48, Math.max(0, t - zoomLast));
    zoomLast = t;
    const k = 1 - Math.exp(-dt / 65);
    const lz = Math.log(view.zoom);
    const lt = Math.log(zoomTarget);
    let done = Math.abs(lt - lz) < 0.003;
    const nz = done ? zoomTarget : Math.exp(lz + (lt - lz) * k);
    let px: number;
    let py: number;
    if (zoomGoalPan) {
      px = view.panX + (zoomGoalPan.x - view.panX) * k;
      py = view.panY + (zoomGoalPan.y - view.panY) * k;
      done = done && Math.hypot(zoomGoalPan.x - px, zoomGoalPan.y - py) < 0.5;
      if (done) {
        px = zoomGoalPan.x;
        py = zoomGoalPan.y;
      }
    } else {
      px = zoomAnchor.sx - nz * zoomAnchor.qx;
      py = zoomAnchor.sy - nz * zoomAnchor.qy;
    }
    const p = clampPan(px, py, nz);
    view = { zoom: nz, panX: p.x, panY: p.y };
    zoomRaf = done ? 0 : requestAnimationFrame(zoomStep);
    if (done) zoomGoalPan = null;
  }
  /** Animated zoom anchored at (sx, sy), relative to the stage centre. */
  function zoomToward(z: number, sx = 0, sy = 0) {
    zoomTarget = clamp(z, ZOOM_MIN, ZOOM_MAX);
    zoomGoalPan = null;
    zoomAnchor = {
      sx,
      sy,
      qx: (sx - view.panX) / view.zoom,
      qy: (sy - view.panY) / view.zoom,
    };
    kickZoomAnim();
  }
  function animateViewTo(z: number, px: number, py: number) {
    zoomTarget = clamp(z, ZOOM_MIN, ZOOM_MAX);
    zoomGoalPan = { x: px, y: py };
    kickZoomAnim();
  }
  function fitView() {
    animateViewTo(1, 0, 0);
  }
  function oneToOne() {
    if (!layout) return;
    animateViewTo(1 / (layout.scale * (window.devicePixelRatio || 1)), 0, 0);
  }
  function zoomBy(f: number) {
    zoomToward(zoomTarget * f);
  }
  function onZoomSlider(e: Event) {
    stopZoomAnim();
    zoomAt(2 ** Number((e.currentTarget as HTMLInputElement).value), 0, 0);
    zoomTarget = view.zoom;
  }

  function wheelAction(node: HTMLElement) {
    const h = (e: WheelEvent) => onWheel(e);
    node.addEventListener('wheel', h, { passive: false });
    return { destroy: () => node.removeEventListener('wheel', h) };
  }
  function onWheel(e: WheelEvent) {
    e.preventDefault();
    if (!layout || !stageEl) return;
    const { cx, cy } = stageCenter();
    let dy = e.deltaY;
    if (e.deltaMode === 1) dy *= 33;
    else if (e.deltaMode === 2) dy *= stageH;
    dy = clamp(dy, -400, 400);
    // Trackpad pinch arrives as ctrl+wheel with small deltas.
    const factor = Math.exp(-dy * (e.ctrlKey ? 0.012 : 0.0018));
    zoomToward(zoomTarget * factor, e.clientX - cx, e.clientY - cy);
  }

  const pointers = new Map<number, { x: number; y: number }>();
  let panDrag: {
    px: number;
    py: number;
    ox: number;
    oy: number;
    moved: boolean;
  } | null = null;
  let pinch: { dist: number; zoom: number; mx: number; my: number } | null =
    null;
  let suppressClick = false;

  function onStageDown(e: PointerEvent) {
    if (!stageEl || !layout) return;
    if ((e.target as HTMLElement).closest('.stage-ui')) return;
    const wantsPan = e.button === 1 || (e.button === 0 && !cropMode);
    if (!wantsPan) return;
    const marking = markupActive && e.button === 0 && !spaceDown;
    e.preventDefault();
    stopZoomAnim();
    stageEl.setPointerCapture(e.pointerId);
    pointers.set(e.pointerId, { x: e.clientX, y: e.clientY });
    if (pointers.size === 2) {
      cancelMarkDrag(); // a second finger turns drawing into pinch-zoom
      const [a, b] = [...pointers.values()];
      const { cx, cy } = stageCenter();
      pinch = {
        dist: Math.hypot(a.x - b.x, a.y - b.y) || 1,
        zoom: view.zoom,
        mx: (a.x + b.x) / 2 - cx,
        my: (a.y + b.y) / 2 - cy,
      };
      panDrag = null;
    } else if (pointers.size === 1) {
      if (marking) {
        markDown(e);
        return;
      }
      panDrag = {
        px: e.clientX,
        py: e.clientY,
        ox: view.panX,
        oy: view.panY,
        moved: false,
      };
    }
  }
  /** Brush-size ring that follows the pointer for the brush-like markup tools. */
  let hoverPt = $state<{ x: number; y: number } | null>(null);
  function trackHover(e: PointerEvent) {
    if (
      !stageEl ||
      !markupActive ||
      spaceDown ||
      e.pointerType === 'touch' ||
      !(markTool === 'brush' || markTool === 'blur' || markTool === 'pixel')
    ) {
      hoverPt = null;
      return;
    }
    const r = stageEl.getBoundingClientRect();
    hoverPt = { x: e.clientX - r.left, y: e.clientY - r.top };
  }
  let ringPx = $derived(
    layout && srcDims && natSize
      ? Math.max(
          4,
          (markTool === 'blur' || markTool === 'pixel'
            ? markStyle.regionSize
            : markStyle.stroke) *
            (Math.min(natSize.w, natSize.h) / 100) *
            ((layout.scale * view.zoom) / 1),
        )
      : 0,
  );
  function onStageMove(e: PointerEvent) {
    trackHover(e);
    if (!pointers.has(e.pointerId)) return;
    pointers.set(e.pointerId, { x: e.clientX, y: e.clientY });
    if (markDrag && pointers.size === 1) {
      markMove(e);
      return;
    }
    if (pinch && pointers.size >= 2) {
      const [a, b] = [...pointers.values()];
      const { cx, cy } = stageCenter();
      const mx = (a.x + b.x) / 2 - cx;
      const my = (a.y + b.y) / 2 - cy;
      // two-finger drag pans, spread/pinch zooms around the midpoint
      view = {
        ...view,
        panX: view.panX + (mx - pinch.mx),
        panY: view.panY + (my - pinch.my),
      };
      pinch.mx = mx;
      pinch.my = my;
      zoomAt(
        (pinch.zoom * Math.hypot(a.x - b.x, a.y - b.y)) / pinch.dist,
        mx,
        my,
      );
      zoomTarget = view.zoom;
      suppressClick = true;
      return;
    }
    if (!panDrag) return;
    const dx = e.clientX - panDrag.px;
    const dy = e.clientY - panDrag.py;
    if (!panDrag.moved && Math.hypot(dx, dy) < 4) return;
    panDrag.moved = true;
    panning = true;
    const p = clampPan(panDrag.ox + dx, panDrag.oy + dy, view.zoom);
    view = { ...view, panX: p.x, panY: p.y };
  }
  function onStageUp(e: PointerEvent) {
    if (!pointers.delete(e.pointerId)) return;
    if (markDrag) markUp();
    if (pointers.size < 2) pinch = null;
    if (pointers.size === 0) {
      if (panDrag?.moved || suppressClick) {
        suppressClick = true; // the click that follows a drag must not close the editor
        setTimeout(() => (suppressClick = false), 60);
      }
      panDrag = null;
      panning = false;
    } else if (pointers.size === 1) {
      const [p] = [...pointers.values()];
      panDrag = { px: p.x, py: p.y, ox: view.panX, oy: view.panY, moved: true };
    }
  }
  function insideFrame(e: MouseEvent) {
    if (!frameEl) return false;
    const r = frameEl.getBoundingClientRect();
    return (
      e.clientX >= r.left &&
      e.clientX <= r.right &&
      e.clientY >= r.top &&
      e.clientY <= r.bottom
    );
  }
  function onStageClick(e: MouseEvent) {
    if (suppressClick || cropMode || markupActive) return;
    if ((e.target as HTMLElement).closest('.stage-ui')) return;
    if (!insideFrame(e)) closeEditor();
  }
  function onStageDblClick(e: MouseEvent) {
    if (
      cropMode ||
      markupActive ||
      !layout ||
      !insideFrame(e) ||
      (e.target as HTMLElement).closest('.stage-ui')
    )
      return;
    if (Math.abs(view.zoom - 1) > 0.05) return fitView();
    const { cx, cy } = stageCenter();
    zoomToward(2.5, e.clientX - cx, e.clientY - cy);
  }

  // ── Crop ───────────────────────────────────────────────────────────────────
  // The draft lives in DISPLAY space (what the user sees, as % of the displayed
  // image). It is converted to natural space on Apply, so later rotations or
  // flips keep the same pixels.
  type CropAction =
    | 'none'
    | 'draw'
    | 'move'
    | 'resize-tl'
    | 'resize-t'
    | 'resize-tr'
    | 'resize-r'
    | 'resize-br'
    | 'resize-b'
    | 'resize-bl'
    | 'resize-l';

  let cropDraft = $state<Rect | null>(null);
  let cropRatio = $state<number | null>(null); // w/h in display space, null = free
  let cropAction = $state<CropAction>('none');
  let cropCursor = $state('crosshair');
  let overlayEl = $state<HTMLDivElement>();
  let cropStart: { x: number; y: number } | null = null;
  let cropBackup: Rect | null = null;
  let cropActionStart: {
    px: number;
    py: number;
    rx: number;
    ry: number;
    rw: number;
    rh: number;
  } | null = null;

  const ACTION_CURSOR: Record<CropAction, string> = {
    none: 'crosshair',
    draw: 'crosshair',
    move: 'move',
    'resize-tl': 'nwse-resize',
    'resize-br': 'nwse-resize',
    'resize-tr': 'nesw-resize',
    'resize-bl': 'nesw-resize',
    'resize-t': 'ns-resize',
    'resize-b': 'ns-resize',
    'resize-l': 'ew-resize',
    'resize-r': 'ew-resize',
  };

  /** h% = w% · k keeps the locked pixel ratio on a non-square frame. */
  function ratioK(): number | null {
    if (!cropRatio || !layout) return null;
    return layout.dispW / layout.dispH / cropRatio;
  }
  function originalRatio(): number {
    if (!natSize) return 1;
    return quarter ? natSize.h / natSize.w : natSize.w / natSize.h;
  }
  function ratioValue(v: number | 'original' | null): number | null {
    return v === 'original' ? originalRatio() : v;
  }
  function ratioActive(v: number | 'original' | null) {
    const r = ratioValue(v);
    if (r === null || cropRatio === null) return r === cropRatio;
    return Math.abs(r - cropRatio) < 1e-3;
  }
  /** Largest rect of the locked ratio inside `d`, centred. */
  function fitRatio(d: Rect, k: number): Rect {
    let w = d.w;
    let h = w * k;
    if (h > d.h) {
      h = d.h;
      w = h / k;
    }
    return { x: d.x + (d.w - w) / 2, y: d.y + (d.h - h) / 2, w, h };
  }
  function setRatio(v: number | 'original' | null) {
    if (!cropMode) enterCropMode();
    if (!cropMode) return;
    cropRatio = ratioValue(v);
    const k = ratioK();
    if (k && cropDraft) cropDraft = fitRatio(cropDraft, k);
  }

  function enterCropMode() {
    if (cropMode || !natSize) return;
    resetView();
    showOriginal = false;
    cropDraft = edit.crop
      ? rectToDisplay(edit.crop, edit)
      : { x: 0, y: 0, w: 100, h: 100 };
    cropAction = 'none';
    cropMode = true;
  }
  function exitCrop() {
    cropMode = false;
    cropDraft = null;
    cropAction = 'none';
    cropStart = cropActionStart = cropBackup = null;
    resetView();
  }
  function cancelCrop() {
    exitCrop();
  }
  function applyCrop() {
    if (!cropMode || !cropDraft || cropDraft.w < 0.5 || cropDraft.h < 0.5)
      return;
    const d = cropDraft;
    const full = d.x < 0.1 && d.y < 0.1 && d.w > 99.8 && d.h > 99.8;
    const nat = full ? null : sanitizeRect(rectToNatural(d, edit));
    exitCrop();
    if (JSON.stringify(nat) !== JSON.stringify(edit.crop))
      update({ crop: nat });
  }
  function resetCrop() {
    if (cropMode) {
      cropDraft = { x: 0, y: 0, w: 100, h: 100 };
      const k = ratioK();
      if (k) cropDraft = fitRatio(cropDraft, k);
      return;
    }
    if (edit.crop) update({ crop: null });
  }

  function overlayPct(cx: number, cy: number) {
    const r = overlayEl!.getBoundingClientRect();
    return {
      x: clamp(((cx - r.left) / r.width) * 100, 0, 100),
      y: clamp(((cy - r.top) / r.height) * 100, 0, 100),
    };
  }

  function hitTest(p: { x: number; y: number }, d: Rect | null): CropAction {
    if (!d || d.w < 0.5 || d.h < 0.5) return 'draw';
    const r = overlayEl!.getBoundingClientRect();
    const hx = Math.min((14 / r.width) * 100, d.w * 0.34); // ~14px grab zone
    const hy = Math.min((14 / r.height) * 100, d.h * 0.34);
    const ex = d.x + d.w;
    const ey = d.y + d.h;
    const nearL = Math.abs(p.x - d.x) <= hx;
    const nearR = Math.abs(p.x - ex) <= hx;
    const nearT = Math.abs(p.y - d.y) <= hy;
    const nearB = Math.abs(p.y - ey) <= hy;
    const withinX = p.x >= d.x - hx && p.x <= ex + hx;
    const withinY = p.y >= d.y - hy && p.y <= ey + hy;
    if (nearL && nearT && withinX && withinY) return 'resize-tl';
    if (nearR && nearT && withinX && withinY) return 'resize-tr';
    if (nearR && nearB && withinX && withinY) return 'resize-br';
    if (nearL && nearB && withinX && withinY) return 'resize-bl';
    if (nearT && withinX) return 'resize-t';
    if (nearB && withinX) return 'resize-b';
    if (nearL && withinY) return 'resize-l';
    if (nearR && withinY) return 'resize-r';
    if (p.x >= d.x && p.x <= ex && p.y >= d.y && p.y <= ey) return 'move';
    return 'draw';
  }

  function onCropDown(e: PointerEvent) {
    if (e.button !== 0) return; // let middle-button panning bubble to the stage
    e.preventDefault();
    e.stopPropagation();
    (e.currentTarget as HTMLElement).setPointerCapture(e.pointerId);
    const p = overlayPct(e.clientX, e.clientY);
    let action = hitTest(p, cropDraft);
    // A selection that already covers the whole image can't be "moved" — treat as a fresh draw.
    if (
      action === 'move' &&
      cropDraft &&
      cropDraft.w > 99.5 &&
      cropDraft.h > 99.5
    )
      action = 'draw';
    cropAction = action;
    if (action === 'draw') {
      cropBackup = cropDraft ? { ...cropDraft } : null;
      cropStart = p;
      cropDraft = { x: p.x, y: p.y, w: 0, h: 0 };
      cropActionStart = null;
    } else if (cropDraft) {
      cropActionStart = {
        px: p.x,
        py: p.y,
        rx: cropDraft.x,
        ry: cropDraft.y,
        rw: cropDraft.w,
        rh: cropDraft.h,
      };
    }
  }

  function onCropMove(e: PointerEvent) {
    if (cropAction === 'none') {
      cropCursor = cropDraft
        ? ACTION_CURSOR[hitTest(overlayPct(e.clientX, e.clientY), cropDraft)]
        : 'crosshair';
      return;
    }
    const p = overlayPct(e.clientX, e.clientY);
    const k = ratioK();

    if (cropAction === 'draw' && cropStart) {
      const sx = p.x >= cropStart.x ? 1 : -1;
      const sy = p.y >= cropStart.y ? 1 : -1;
      let w = Math.abs(p.x - cropStart.x);
      let h = Math.abs(p.y - cropStart.y);
      if (k) {
        w = Math.max(w, h / k);
        const maxW = Math.min(
          sx > 0 ? 100 - cropStart.x : cropStart.x,
          (sy > 0 ? 100 - cropStart.y : cropStart.y) / k,
        );
        w = Math.min(w, maxW);
        h = w * k;
      }
      cropDraft = {
        x: sx > 0 ? cropStart.x : cropStart.x - w,
        y: sy > 0 ? cropStart.y : cropStart.y - h,
        w,
        h,
      };
      return;
    }

    if (!cropActionStart || !cropDraft) return;
    const { px, py, rx, ry, rw, rh } = cropActionStart;
    const dx = p.x - px;
    const dy = p.y - py;

    if (cropAction === 'move') {
      cropDraft = {
        x: clamp(rx + dx, 0, 100 - rw),
        y: clamp(ry + dy, 0, 100 - rh),
        w: rw,
        h: rh,
      };
      return;
    }

    // NB: parse the handle suffix — "resize-…" itself contains the letter "r".
    const side = cropAction.slice('resize-'.length);
    const L = side.includes('l');
    const R = side.includes('r');
    const T = side.includes('t');
    const B = side.includes('b');
    const MIN = 2;
    let x = rx;
    let y = ry;
    let w = rw;
    let h = rh;
    if (L) {
      x = clamp(rx + dx, 0, rx + rw - MIN);
      w = rx + rw - x;
    }
    if (R) w = clamp(rw + dx, MIN, 100 - rx);
    if (T) {
      y = clamp(ry + dy, 0, ry + rh - MIN);
      h = ry + rh - y;
    }
    if (B) h = clamp(rh + dy, MIN, 100 - ry);

    if (k) {
      const horiz = L || R;
      const vert = T || B;
      let nw = w;
      let nh = h;
      if (horiz && vert) {
        if (Math.abs(w - rw) / rw >= Math.abs(h - rh) / rh) nh = nw * k;
        else nw = nh / k;
      } else if (horiz) nh = nw * k;
      else nw = nh / k;
      // anchor = the edge/corner opposite the dragged handle (or the centre of an untouched axis)
      const ax = L ? rx + rw : R ? rx : rx + rw / 2;
      const ay = T ? ry + rh : B ? ry : ry + rh / 2;
      const left = L ? 1 : R ? 0 : 0.5;
      const top = T ? 1 : B ? 0 : 0.5;
      // extents on each side of the anchor, then shrink until inside 0–100
      const eL = nw * left;
      const eR = nw * (1 - left);
      const eT = nh * top;
      const eB = nh * (1 - top);
      let f = 1;
      if (eL > 0) f = Math.min(f, ax / eL);
      if (eR > 0) f = Math.min(f, (100 - ax) / eR);
      if (eT > 0) f = Math.min(f, ay / eT);
      if (eB > 0) f = Math.min(f, (100 - ay) / eB);
      nw *= f;
      nh *= f;
      if (nw < MIN) {
        nw = MIN;
        nh = nw * k;
      }
      if (nh < MIN) {
        nh = MIN;
        nw = nh / k;
      }
      x = clamp(ax - nw * left, 0, 100 - nw);
      y = clamp(ay - nh * top, 0, 100 - nh);
      w = nw;
      h = nh;
    }
    cropDraft = { x, y, w, h };
  }

  function onCropUp(e: PointerEvent) {
    e.stopPropagation();
    // A bare click while drawing shouldn't wipe the existing selection.
    if (
      cropAction === 'draw' &&
      cropDraft &&
      (cropDraft.w < 1 || cropDraft.h < 1)
    ) {
      cropDraft = cropBackup;
    }
    cropAction = 'none';
    cropStart = cropActionStart = cropBackup = null;
  }

  // ── Markup ─────────────────────────────────────────────────────────────────
  const MARK_TOOLS: { id: MarkTool; label: string; key: string }[] = [
    { id: 'select', label: 'Select', key: 'S' },
    { id: 'brush', label: 'Brush', key: 'B' },
    { id: 'line', label: 'Line', key: 'L' },
    { id: 'arrow', label: 'Arrow', key: 'A' },
    { id: 'rect', label: 'Rectangle', key: 'M' },
    { id: 'ellipse', label: 'Ellipse', key: 'E' },
    { id: 'text', label: 'Text', key: 'T' },
    { id: 'blur', label: 'Blur', key: 'U' },
    { id: 'pixel', label: 'Pixelate', key: 'X' },
  ];
  const MARK_KEYS: Record<string, MarkTool> = Object.fromEntries(
    MARK_TOOLS.map((t) => [t.key.toLowerCase(), t.id]),
  );
  let markDrag: {
    mode: 'draw' | 'move';
    start: Pt;
    orig: Anno | null;
    moved: boolean;
  } | null = null;

  const round4 = (v: number) => Math.round(v * 10000) / 10000;
  /** Pointer position → coordinates normalised to the natural image. */
  function natPoint(cx: number, cy: number): Pt | null {
    if (!frameEl || !natSize || !markView) return null;
    const r = frameEl.getBoundingClientRect();
    if (!r.width || !r.height) return null;
    const x = clamp((cx - r.left) / r.width, 0, 1);
    const y = clamp((cy - r.top) / r.height, 0, 1);
    const [u, v] = toNatural(x, y, edit);
    return [
      round4((markView.sx + u * markView.sw) / natSize.w),
      round4((markView.sy + v * markView.sh) / natSize.h),
    ];
  }
  function nextAnnoId() {
    return Math.max(0, ...edit.annotations.map((a) => a.id)) + 1;
  }
  function setAnnos(list: Anno[], key: string | null = null) {
    update({ annotations: list }, key);
  }
  function chooseTool(t: MarkTool) {
    markTool = t;
    if (t !== 'select') selectedId = null;
  }

  function pickAnno(p: Pt): Anno | null {
    if (!natSize || !frameEl || !markView) return null;
    const px = p[0] * natSize.w;
    const py = p[1] * natSize.h;
    const tol = 6 * (markView.sw / frameEl.getBoundingClientRect().width); // ≈ 6 screen px
    for (let i = edit.annotations.length - 1; i >= 0; i--) {
      const g = annoGeom(edit.annotations[i], natSize.w, natSize.h);
      if (annoHit(g, px, py, tol)) return edit.annotations[i];
    }
    return null;
  }

  function markDown(e: PointerEvent) {
    const p = natPoint(e.clientX, e.clientY);
    if (!p) return;
    if (markTool === 'select') {
      const hit = pickAnno(p);
      selectedId = hit?.id ?? null;
      if (hit) markDrag = { mode: 'move', start: p, orig: hit, moved: false };
      return;
    }
    if (markTool === 'text') {
      const a: Anno = {
        id: nextAnnoId(),
        kind: 'text',
        color: markStyle.color,
        size: markStyle.textSize,
        pts: [p],
        fill: 0,
        text: 'Text',
        bold: markStyle.bold,
        outline: markStyle.outline,
        amount: 0,
        soft: 0,
      };
      setAnnos([...edit.annotations, a]);
      selectedId = a.id;
      tick().then(() => {
        textInput?.focus();
        textInput?.select();
      });
      return;
    }
    selectedId = null;
    const shape = markTool === 'rect' || markTool === 'ellipse';
    draft = {
      id: -1,
      kind: markTool,
      color: markStyle.color,
      size:
        markTool === 'blur' || markTool === 'pixel'
          ? markStyle.regionSize
          : markStyle.stroke,
      pts:
        markTool === 'brush' || markTool === 'blur' || markTool === 'pixel'
          ? [p]
          : [p, p],
      fill: shape ? markStyle.fill : 0,
      text: '',
      bold: false,
      outline: false,
      amount: markStyle.amount,
      soft: markStyle.soft,
    };
    markDrag = { mode: 'draw', start: p, orig: null, moved: false };
  }

  /** Shift: lines snap to 45°, rectangles / ellipses become squares / circles. */
  function constrainPoint(a0: Pt, q: Pt, kind: AnnoKind): Pt {
    const W = natSize!.w;
    const H = natSize!.h;
    const dx = (q[0] - a0[0]) * W;
    const dy = (q[1] - a0[1]) * H;
    if (kind === 'line' || kind === 'arrow') {
      const step = Math.PI / 4;
      const ang = Math.round(Math.atan2(dy, dx) / step) * step;
      const len = Math.hypot(dx, dy);
      return [
        round4(a0[0] + (Math.cos(ang) * len) / W),
        round4(a0[1] + (Math.sin(ang) * len) / H),
      ];
    }
    const m = Math.max(Math.abs(dx), Math.abs(dy));
    return [
      round4(a0[0] + (Math.sign(dx || 1) * m) / W),
      round4(a0[1] + (Math.sign(dy || 1) * m) / H),
    ];
  }

  function markMove(e: PointerEvent) {
    if (!markDrag || !natSize) return;
    const p = natPoint(e.clientX, e.clientY);
    if (!p) return;
    if (markDrag.mode === 'move') {
      const o = markDrag.orig!;
      const dx = p[0] - markDrag.start[0];
      const dy = p[1] - markDrag.start[1];
      if (!markDrag.moved && Math.hypot(dx * natSize.w, dy * natSize.h) < 3)
        return;
      markDrag.moved = true;
      setAnnos(
        edit.annotations.map((a) =>
          a.id === o.id
            ? {
                ...o,
                pts: o.pts.map(
                  ([x, y]) => [round4(x + dx), round4(y + dy)] as Pt,
                ),
              }
            : a,
        ),
        'amove',
      );
      return;
    }
    if (!draft) return;
    markDrag.moved = true;
    if (draft.kind === 'brush' || isRegion(draft)) {
      const last = draft.pts[draft.pts.length - 1];
      const gap = Math.hypot(
        (p[0] - last[0]) * natSize.w,
        (p[1] - last[1]) * natSize.h,
      );
      if (gap < Math.min(natSize.w, natSize.h) * 0.002) return;
      draft = { ...draft, pts: [...draft.pts, p] };
    } else {
      const a0 = draft.pts[0];
      draft = {
        ...draft,
        pts: [a0, e.shiftKey ? constrainPoint(a0, p, draft.kind) : p],
      };
    }
  }
  function markUp() {
    const d = markDrag;
    markDrag = null;
    if (!d || d.mode !== 'draw' || !draft || !natSize) return;
    const a = draft;
    draft = null;
    const p0 = a.pts[0];
    const p1 = a.pts[a.pts.length - 1];
    const len = Math.hypot(
      (p1[0] - p0[0]) * natSize.w,
      (p1[1] - p0[1]) * natSize.h,
    );
    const tiny =
      a.kind !== 'brush' &&
      !isRegion(a) &&
      len < Math.min(natSize.w, natSize.h) * 0.004;
    if (!tiny) setAnnos([...edit.annotations, { ...a, id: nextAnnoId() }]);
  }
  function cancelMarkDrag() {
    markDrag = null;
    draft = null;
  }

  function setAnnoProp(patch: Partial<Anno>, key = 'aprop') {
    if (selectedId === null) return;
    const id = selectedId;
    setAnnos(
      edit.annotations.map((a) => (a.id === id ? { ...a, ...patch } : a)),
      `${key}:${id}`,
    );
  }
  function pickColor(c: string) {
    markStyle.color = c;
    setAnnoProp({ color: c });
  }
  function setMarkSize(v: number) {
    if (textMode) markStyle.textSize = v;
    else if (regionMode) markStyle.regionSize = v;
    else markStyle.stroke = v;
    setAnnoProp({ size: v }, 'asize');
  }
  function setMarkRegion(key: 'amount' | 'soft', v: number) {
    markStyle[key] = v;
    setAnnoProp({ [key]: v }, `a${key}`);
  }
  function setMarkFill(f: 0 | 1 | 2) {
    markStyle.fill = f;
    setAnnoProp({ fill: f });
  }
  function deleteSelected() {
    if (selectedId === null) return;
    setAnnos(edit.annotations.filter((a) => a.id !== selectedId));
    selectedId = null;
  }
  function nudgeSelected(dx: number, dy: number) {
    if (!selAnno) return;
    const id = selAnno.id;
    setAnnos(
      edit.annotations.map((a) =>
        a.id === id
          ? {
              ...a,
              pts: a.pts.map(
                ([x, y]) => [round4(x + dx), round4(y + dy)] as Pt,
              ),
            }
          : a,
      ),
      `anudge:${id}`,
    );
  }
  function annoLabel(a: Anno): string {
    if (a.kind === 'text') return a.text.split('\n')[0].slice(0, 24) || 'Text';
    return {
      brush: 'Brush stroke',
      line: 'Line',
      arrow: 'Arrow',
      rect: 'Rectangle',
      ellipse: 'Ellipse',
      text: 'Text',
      blur: 'Blur',
      pixel: 'Pixelate',
    }[a.kind];
  }

  // ── Curves editor ──────────────────────────────────────────────────────────
  const CURVE_PAD = 10;
  const CURVE_VB = 255 + CURVE_PAD * 2;
  let curvePts = $derived(edit.curves?.[curveChan] ?? IDENT_PTS());
  let curveLine = $derived.by(() => {
    const f = makeCurve(curvePts);
    const pts: string[] = [];
    for (let x = 0; x <= 255; x += 3)
      pts.push(`${x},${(255 - f(x / 255) * 255).toFixed(1)}`);
    pts.push(`255,${(255 - f(1) * 255).toFixed(1)}`);
    return pts.join(' ');
  });
  let curveDrag: number | null = null;

  function curveData(e: PointerEvent | MouseEvent): Pt {
    const r = curveEl!.getBoundingClientRect();
    const x = ((e.clientX - r.left) / r.width) * CURVE_VB - CURVE_PAD;
    const y = 255 - (((e.clientY - r.top) / r.height) * CURVE_VB - CURVE_PAD);
    return [clamp(x, 0, 255), clamp(y, 0, 255)];
  }
  function setCurvePts(pts: Pt[]) {
    const cur: Curves = edit.curves ?? {
      rgb: IDENT_PTS(),
      r: IDENT_PTS(),
      g: IDENT_PTS(),
      b: IDENT_PTS(),
    };
    const next: Curves = { ...cur, [curveChan]: pts };
    update({ curves: curvesActive(next) ? next : null }, 'curve');
  }
  function nearestPoint(x: number, y: number): { i: number; d: number } {
    let best = { i: -1, d: Infinity };
    curvePts.forEach((p, i) => {
      const d = Math.hypot(p[0] - x, p[1] - y);
      if (d < best.d) best = { i, d };
    });
    return best;
  }
  function onCurveDown(e: PointerEvent) {
    if (!curveEl) return;
    e.preventDefault();
    curveEl.setPointerCapture(e.pointerId);
    const [x, y] = curveData(e);
    const tol = (14 / curveEl.getBoundingClientRect().width) * CURVE_VB;
    const near = nearestPoint(x, y);
    if (near.i >= 0 && near.d <= tol) {
      curveDrag = near.i;
      return;
    }
    const nx = Math.round(x);
    if (curvePts.some((p) => p[0] === nx)) return;
    const pts = [...curvePts, [nx, Math.round(y)] as Pt].sort(
      (a, b) => a[0] - b[0],
    );
    curveDrag = pts.findIndex((p) => p[0] === nx);
    setCurvePts(pts);
  }
  function onCurveMove(e: PointerEvent) {
    if (curveDrag === null) return;
    const [x, y] = curveData(e);
    const pts = curvePts.map((p) => [...p] as Pt);
    const i = curveDrag;
    if (i === 0 || i === pts.length - 1) pts[i][1] = Math.round(y);
    else
      pts[i] = [
        clamp(Math.round(x), pts[i - 1][0] + 1, pts[i + 1][0] - 1),
        Math.round(y),
      ];
    setCurvePts(pts);
  }
  function onCurveUp() {
    curveDrag = null;
  }
  function onCurveDbl(e: MouseEvent) {
    const [x, y] = curveData(e);
    const near = nearestPoint(x, y);
    const tol = (14 / curveEl!.getBoundingClientRect().width) * CURVE_VB;
    if (near.i > 0 && near.i < curvePts.length - 1 && near.d <= tol)
      setCurvePts(curvePts.filter((_, i) => i !== near.i));
  }
  function applyCurvePreset(pts: Pt[]) {
    setCurvePts(pts.map((p) => [...p] as Pt));
  }
  function resetCurves() {
    if (edit.curves) update({ curves: null });
  }

  // ── Histogram + auto tone ──────────────────────────────────────────────────
  function computeHist(c: HTMLCanvasElement): Hist | null {
    try {
      const d = c.getContext('2d')!.getImageData(0, 0, c.width, c.height).data;
      const h: Hist = {
        r: new Array(256).fill(0),
        g: new Array(256).fill(0),
        b: new Array(256).fill(0),
        l: new Array(256).fill(0),
      };
      for (let i = 0; i < d.length; i += 4) {
        h.r[d[i]]++;
        h.g[d[i + 1]]++;
        h.b[d[i + 2]]++;
        h.l[
          Math.round(0.2126 * d[i] + 0.7152 * d[i + 1] + 0.0722 * d[i + 2])
        ]++;
      }
      return h;
    } catch {
      return null; // tainted canvas (cross-origin image) — no histogram
    }
  }
  const HIST_H = 64;
  /** Area path scaled against a cap (99.5th percentile) so clipped end bins don't flatten the rest. */
  function histPath(bins: number[], cap: number): string {
    let d = `M0 ${HIST_H}`;
    for (let i = 0; i < 256; i++) {
      d += `L${i} ${(HIST_H - Math.min(1, bins[i] / cap) * HIST_H).toFixed(1)}`;
    }
    return d + `L255 ${HIST_H}Z`;
  }
  function histCap(h: Hist): number {
    const all = [
      ...h.r.slice(1, 255),
      ...h.g.slice(1, 255),
      ...h.b.slice(1, 255),
      ...h.l.slice(1, 255),
    ].sort((a, b) => a - b);
    return Math.max(1, all[Math.floor(all.length * 0.995)] || 1);
  }
  let histOutPaths = $derived.by(() => {
    if (!histOut) return null;
    const cap = histCap(histOut);
    return {
      r: histPath(histOut.r, cap),
      g: histPath(histOut.g, cap),
      b: histPath(histOut.b, cap),
    };
  });
  let histInPath = $derived(
    histIn ? histPath(histIn.l, histCap(histIn)) : null,
  );

  let histActive = $derived(editorOpen && sidebarOpen && tab === 'tone');
  $effect(() => {
    const im = fullImage;
    const crop = edit.crop;
    if (!im || !histActive) return;
    const t = setTimeout(() => {
      histIn = computeHist(
        drawEdited(
          im,
          { ...DEFAULT_EDIT, crop },
          { maxSide: 256, marks: false, quiet: true },
        ),
      );
    }, 40);
    return () => clearTimeout(t);
  });
  $effect(() => {
    const im = fullImage;
    const e = edit;
    if (!im || !histActive) return;
    const t = setTimeout(() => {
      histOut = computeHist(
        drawEdited(
          im,
          { ...e, rotation: 0, flipH: false, flipV: false, annotations: [] },
          { maxSide: 256, marks: false, quiet: true },
        ),
      );
    }, 90);
    return () => clearTimeout(t);
  });

  /** Levels from the 0.5 % / 99.5 % points of the luminance histogram + a gentle midtone pull. */
  function autoTone() {
    if (!histIn) return;
    const l = histIn.l;
    const total = l.reduce((a, b) => a + b, 0);
    if (!total) return;
    let acc = 0;
    let black = 0;
    for (; black < 254; black++) {
      acc += l[black];
      if (acc >= total * 0.005) break;
    }
    acc = 0;
    let white = 255;
    for (; white > 1; white--) {
      acc += l[white];
      if (acc >= total * 0.005) break;
    }
    if (white - black < 12) return;
    let mean = 0;
    for (let i = 0; i < 256; i++) mean += i * l[i];
    mean = clamp((mean / total - black) / (white - black), 0.05, 0.95);
    let gamma = Math.log(mean) / Math.log(0.5);
    gamma = clamp(1 + (gamma - 1) * 0.7, 0.6, 1.8);
    update({
      lvlBlack: black,
      lvlWhite: white,
      lvlGamma: Math.round(gamma * 100),
    });
  }

  // Keep the live SVG filter in sync (a persistent <filter>; only its children change).
  $effect(() => {
    if (fxFilterEl) fxFilterEl.innerHTML = fxPrimitives(viewEdit, fxBasis);
    if (fxLiteEl) fxLiteEl.innerHTML = fxPrimitives(viewEdit, fxBasis, true);
  });

  // ── Delete ─────────────────────────────────────────────────────────────────
  function askDelete(img: ImageFile) {
    deleteError = '';
    deleteTarget = img;
  }
  async function confirmDelete() {
    const target = deleteTarget;
    if (!target) return;
    deleting = true;
    deleteError = '';
    try {
      const res = await fetch(`/images/${encodeURIComponent(target.id)}`, {
        method: 'DELETE',
      });
      if (!res.ok) throw new Error(String(res.status));
      const idx = images.findIndex((i) => i.src === target.src);
      const neighbour = images[idx + 1] ?? images[idx - 1] ?? null;
      images = images.filter((i) => i.src !== target.src);
      delete loadStates[target.src];
      if (allEdits[target.src]) {
        const next = { ...allEdits };
        delete next[target.src];
        allEdits = next;
        saveAllLocal(next);
      }
      if (editorImage?.src === target.src) {
        pendingSave = null;
        clearTimeout(saveTimer);
        if (neighbour) openEditor(neighbour);
        else closeEditor();
      }
      deleteTarget = null;
    } catch {
      deleteError = 'Could not delete this image. Please try again.';
    } finally {
      deleting = false;
    }
  }

  // ── Keyboard ───────────────────────────────────────────────────────────────
  function onKeydown(e: KeyboardEvent) {
    if (uploadOpen) {
      if (e.key === 'Escape') closeUpload();
      return;
    }
    if (!editorOpen) return;
    if (deleteTarget) {
      if (e.key === 'Escape') deleteTarget = null;
      return;
    }
    const t = e.target as HTMLElement | null;
    const tag = t?.tagName;
    const onRange = tag === 'INPUT' && (t as HTMLInputElement).type === 'range';
    if (tag === 'TEXTAREA' || tag === 'SELECT' || (tag === 'INPUT' && !onRange))
      return;

    const k = e.key;
    const lower = k.toLowerCase();
    const accel = e.ctrlKey || e.metaKey;

    if (k === ' ' && markupActive && tag !== 'BUTTON') {
      spaceDown = true; // hold Space to pan while a markup tool is active
      e.preventDefault();
      return;
    }
    if (k === 'Escape') {
      if (cropMode) cancelCrop();
      else if (markDrag) cancelMarkDrag();
      else if (selectedId !== null) selectedId = null;
      else closeEditor();
      return;
    }
    if (accel) {
      if (lower === 'z') {
        e.preventDefault();
        if (e.shiftKey) redo();
        else undo();
      } else if (lower === 'y') {
        e.preventDefault();
        redo();
      } else if (lower === 'd') {
        e.preventDefault();
        if (editorImage) download(editorImage, undefined, edit);
      }
      return;
    }
    if (e.altKey) return;

    if (markupActive && MARK_KEYS[lower] && !e.shiftKey) {
      chooseTool(MARK_KEYS[lower]);
      return;
    }
    if (
      markupActive &&
      selAnno &&
      !onRange &&
      (k === 'ArrowLeft' ||
        k === 'ArrowRight' ||
        k === 'ArrowUp' ||
        k === 'ArrowDown')
    ) {
      e.preventDefault();
      const step = e.shiftKey ? 0.01 : 0.002;
      nudgeSelected(
        k === 'ArrowLeft' ? -step : k === 'ArrowRight' ? step : 0,
        k === 'ArrowUp' ? -step : k === 'ArrowDown' ? step : 0,
      );
      return;
    }

    if ((k === 'ArrowLeft' || k === 'ArrowRight') && !onRange) {
      e.preventDefault();
      navigate(k === 'ArrowLeft' ? -1 : 1);
    } else if (lower === 'r') rotate(e.shiftKey ? -90 : 90);
    else if (lower === 'h') toggleFlipH();
    else if (lower === 'v') toggleFlipV();
    else if (lower === 'c') (cropMode ? cancelCrop : enterCropMode)();
    else if (k === 'Enter' && cropMode && tag !== 'BUTTON') applyCrop();
    else if (lower === 'p') sidebarOpen = !sidebarOpen;
    else if (k === '0') fitView();
    else if (k === '1') oneToOne();
    else if (k === '+' || k === '=') zoomBy(1.25);
    else if (k === '-' || k === '_') zoomBy(0.8);
    else if (lower === 'o' && !cropMode) showOriginal = true;
    else if (
      (k === 'Delete' || k === 'Backspace') &&
      markupActive &&
      selectedId !== null
    )
      deleteSelected();
    else if (k === 'Delete' && editorImage) askDelete(editorImage);
  }
  function onKeyup(e: KeyboardEvent) {
    if (e.key.toLowerCase() === 'o') showOriginal = false;
    if (e.key === ' ') spaceDown = false;
  }
  function onWindowBlur() {
    showOriginal = false;
    spaceDown = false;
  }
  function holdCompare(on: boolean) {
    if (!cropMode) showOriginal = on;
  }

  // ── Cropped / region preview ───────────────────────────────────────────────
  // The photo becomes a canvas while a crop is applied or blur / pixelate strokes
  // exist. Rotation / flip / colour filters / zoom stay CSS-only, so none of
  // those ever re-render the canvas.
  let cropCanvas = $state<HTMLCanvasElement>();
  let regionAnnos = $derived(annoList.filter(isRegion));
  let regionDrawn = $state(false);
  let previewBase: { key: string; rc: RegionCtx } | null = null;
  $effect(() => {
    const c = cropApplied;
    const im = fullImage;
    const cv = cropCanvas;
    const nat = natSize;
    const regs = regionAnnos;
    if (!cv || !im || !nat || (!c && !regs.length)) {
      regionDrawn = false;
      previewBase = null;
      return;
    }
    const r = c
      ? cropPixels(c, nat.w, nat.h)
      : { sx: 0, sy: 0, sw: nat.w, sh: nat.h };
    const s = Math.min(1, (regs.length ? 4096 : 8192) / Math.max(r.sw, r.sh));
    const w = Math.max(1, Math.round(r.sw * s));
    const h = Math.max(1, Math.round(r.sh * s));
    const ctx = cv.getContext('2d');
    if (!ctx) return;
    if (!regs.length) {
      cv.width = w;
      cv.height = h;
      ctx.imageSmoothingQuality = 'high';
      ctx.drawImage(im, r.sx, r.sy, r.sw, r.sh, 0, 0, w, h);
      regionDrawn = false;
      return;
    }
    // Clean cropped photo, cached while the crop / resolution stays the same.
    const key = `${im.src}|${r.sx},${r.sy},${r.sw},${r.sh}|${w}x${h}`;
    if (previewBase?.key !== key) {
      const base = newCanvas(w, h);
      const bctx = base.getContext('2d')!;
      bctx.imageSmoothingQuality = 'high';
      bctx.drawImage(im, r.sx, r.sy, r.sw, r.sh, 0, 0, w, h);
      previewBase = { key, rc: { base, cache: new Map() } };
    }
    const rc = previewBase.rc;
    if (cv.width !== w || cv.height !== h) {
      cv.width = w;
      cv.height = h;
    }
    ctx.clearRect(0, 0, w, h);
    ctx.drawImage(rc.base, 0, 0);
    paintRegions(ctx, rc, regs, r, nat.w, nat.h);
    regionDrawn = true;
  });
</script>

<svelte:window
  onkeydown={onKeydown}
  onkeyup={onKeyup}
  onblur={onWindowBlur}
  onbeforeunload={flushSave}
  onpagehide={flushSave}
  ondragenter={onDragEnter}
  ondragover={onDragOver}
  ondragleave={onDragLeave}
  ondrop={onDrop}
  onpaste={onPaste}
/>

<input
  bind:this={fileInput}
  type="file"
  hidden
  multiple
  accept="image/png,image/jpeg,image/webp,image/gif"
  onchange={(e) => {
    const el = e.currentTarget;
    addFiles(Array.from(el.files ?? [])); // copy first: clearing the input empties the live FileList
    el.value = '';
  }}
/>

{#snippet icon(name: string, size: number = 14)}
  <svg
    width={size}
    height={size}
    viewBox="0 0 24 24"
    fill="none"
    stroke="currentColor"
    stroke-width="2"
    stroke-linecap="round"
    stroke-linejoin="round"
    aria-hidden="true"
  >
    {#if name === 'x'}
      <line x1="18" y1="6" x2="6" y2="18" /><line
        x1="6"
        y1="6"
        x2="18"
        y2="18"
      />
    {:else if name === 'left'}
      <polyline points="15 18 9 12 15 6" />
    {:else if name === 'right'}
      <polyline points="9 18 15 12 9 6" />
    {:else if name === 'undo'}
      <path d="M3 7v6h6" /><path
        d="M21 17a9 9 0 0 0-9-9 9 9 0 0 0-6 2.3L3 13"
      />
    {:else if name === 'redo'}
      <path d="M21 7v6h-6" /><path
        d="M3 17a9 9 0 0 1 9-9 9 9 0 0 1 6 2.3L21 13"
      />
    {:else if name === 'eye'}
      <path d="M2 12s3.5-7 10-7 10 7 10 7-3.5 7-10 7-10-7-10-7Z" /><circle
        cx="12"
        cy="12"
        r="3"
      />
    {:else if name === 'download'}
      <path d="M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4" /><polyline
        points="7 10 12 15 17 10"
      /><line x1="12" y1="15" x2="12" y2="3" />
    {:else if name === 'upload'}
      <path d="M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4" /><polyline
        points="17 8 12 3 7 8"
      /><line x1="12" y1="3" x2="12" y2="15" />
    {:else if name === 'trash'}
      <polyline points="3 6 5 6 21 6" /><path
        d="M19 6l-1 14a2 2 0 0 1-2 2H8a2 2 0 0 1-2-2L5 6"
      /><path d="M10 11v6" /><path d="M14 11v6" /><path d="M9 6V4h6v2" />
    {:else if name === 'panelOpen'}
      <rect x="3" y="3" width="18" height="18" rx="2" /><line
        x1="15"
        y1="3"
        x2="15"
        y2="21"
      />
    {:else if name === 'panelClosed'}
      <rect x="3" y="3" width="18" height="18" rx="2" /><line
        x1="9"
        y1="3"
        x2="9"
        y2="21"
      />
    {:else if name === 'ccw'}
      <path d="M3 12a9 9 0 1 0 9-9 9.75 9.75 0 0 0-6.74 2.74L3 8" /><path
        d="M3 3v5h5"
      />
    {:else if name === 'cw'}
      <path d="M21 12a9 9 0 1 1-9-9 9.75 9.75 0 0 1 6.74 2.74L21 8" /><path
        d="M21 3v5h-5"
      />
    {:else if name === 'crop'}
      <path d="M6 2v14a2 2 0 0 0 2 2h14" /><path d="M18 22V8a2 2 0 0 0-2-2H2" />
    {:else if name === 'zoomIn'}
      <circle cx="11" cy="11" r="8" /><line
        x1="21"
        y1="21"
        x2="16.65"
        y2="16.65"
      /><line x1="11" y1="8" x2="11" y2="14" /><line
        x1="8"
        y1="11"
        x2="14"
        y2="11"
      />
    {:else if name === 'zoomOut'}
      <circle cx="11" cy="11" r="8" /><line
        x1="21"
        y1="21"
        x2="16.65"
        y2="16.65"
      /><line x1="8" y1="11" x2="14" y2="11" />
    {:else if name === 'select'}
      <path d="M5 3l14 8-6.5 1.8L16 20l-3 1.4-3.5-7.2L5 18z" />
    {:else if name === 'brush'}
      <path d="M12 20h9" /><path
        d="M16.5 3.5a2.121 2.121 0 0 1 3 3L7 19l-4 1 1-4Z"
      />
    {:else if name === 'blur'}
      <path d="M12 3s6 6.2 6 11a6 6 0 0 1-12 0c0-4.8 6-11 6-11Z" /><path
        d="M9.5 15a2.8 2.8 0 0 0 2.5 2.2"
      />
    {:else if name === 'pixel'}
      <rect x="3" y="3" width="7" height="7" /><rect
        x="14"
        y="3"
        width="7"
        height="7"
        fill="currentColor"
        stroke="none"
        opacity="0.45"
      /><rect
        x="3"
        y="14"
        width="7"
        height="7"
        fill="currentColor"
        stroke="none"
        opacity="0.45"
      /><rect x="14" y="14" width="7" height="7" />
    {:else if name === 'line'}
      <line x1="5" y1="19" x2="19" y2="5" />
    {:else if name === 'arrow'}
      <line x1="5" y1="19" x2="19" y2="5" /><polyline points="9 5 19 5 19 15" />
    {:else if name === 'rect'}
      <rect x="4" y="5" width="16" height="14" rx="1" />
    {:else if name === 'ellipse'}
      <ellipse cx="12" cy="12" rx="9" ry="6.5" />
    {:else if name === 'text'}
      <polyline points="5 7 5 4 19 4 19 7" /><line
        x1="12"
        y1="4"
        x2="12"
        y2="20"
      /><line x1="9" y1="20" x2="15" y2="20" />
    {:else if name === 'copy'}
      <rect x="9" y="9" width="11" height="11" rx="2" /><path
        d="M5 15V6a2 2 0 0 1 2-2h9"
      />
    {:else if name === 'wand'}
      <path
        d="M15 4V2M15 16v-2M8 9h2M20 9h2M17.8 11.8 19 13M17.8 6.2 19 5M12.2 6.2 11 5"
      /><path d="m3 21 9-9" />
    {:else if name === 'fit'}
      <path d="M8 3H5a2 2 0 0 0-2 2v3" /><path
        d="M21 8V5a2 2 0 0 0-2-2h-3"
      /><path d="M3 16v3a2 2 0 0 0 2 2h3" /><path
        d="M16 21h3a2 2 0 0 0 2-2v-3"
      />
    {/if}
  </svg>
{/snippet}

{#snippet scrub(
  label: string,
  value: number,
  min: number,
  max: number,
  step: number,
  def: number,
  onInput: (v: number) => number | void,
  show: string,
  centered: boolean = false,
)}
  {@const span = max - min}
  {@const pv = clamp(((value - min) / span) * 100, 0, 100)}
  {@const pd = clamp(((def - min) / span) * 100, 0, 100)}
  {@const po = centered ? pd : 0}
  <div
    class="scrub"
    class:changed={Math.abs(value - def) > 1e-9}
    class:has-def={pd > 2 && pd < 98}
    style="--lo:{Math.min(pv, po)}%;--w:{Math.abs(
      pv - po,
    )}%;--at:{pv}%;--def:{pd}%"
  >
    <input
      type="range"
      class="scrub-in"
      {min}
      {max}
      {step}
      {value}
      aria-label={label}
      title="Drag · arrow keys fine-tune · double-click resets"
      oninput={(e) => {
        const r = onInput(Number(e.currentTarget.value));
        if (typeof r === 'number') e.currentTarget.value = String(r); // levels may clamp against each other
      }}
      ondblclick={() => onInput(def)}
      onchange={(e) => e.currentTarget.blur()}
    />
    <span class="scrub-label">{label}</span>
    <span class="scrub-val">{show}</span>
  </div>
{/snippet}

{#snippet slider(adj: Adjustment)}
  {@const val = edit[adj.key]}
  {@render scrub(
    adj.label,
    val,
    adj.min,
    adj.max,
    1,
    adj.def,
    (v) => setAdj(adj.key, v),
    adj.unit === 'gamma'
      ? (val / 100).toFixed(2)
      : `${adj.min < 0 && adj.def === 0 && val > 0 ? '+' : ''}${Math.round(val)}`,
    adj.def !== adj.min,
  )}
{/snippet}

<!-- Live SVG filter (tone curve, sharpen, clarity, blur, grain): only its children change -->
<svg class="fx-defs" width="0" height="0" aria-hidden="true" focusable="false">
  <defs>
    <filter
      id="vr-fx"
      bind:this={fxFilterEl}
      x="0"
      y="0"
      width="1"
      height="1"
      color-interpolation-filters="sRGB"
    ></filter>
    <filter
      id="vr-fx-lite"
      bind:this={fxLiteEl}
      x="0"
      y="0"
      width="1"
      height="1"
      color-interpolation-filters="sRGB"
    ></filter>
  </defs>
</svg>

<!-- ── Header ─────────────────────────────────────────────────────────────── -->
<header class="header">
  <div class="header-inner">
    <div class="logo">
      <div class="logo-icon">
        <svg
          width="18"
          height="18"
          viewBox="0 0 24 24"
          fill="none"
          stroke="currentColor"
          stroke-width="2"
          stroke-linecap="round"
          stroke-linejoin="round"
        >
          <path
            d="M9.5 2A2.5 2.5 0 0 1 12 4.5v15a2.5 2.5 0 0 1-4.96-.46 2.5 2.5 0 0 1-1.064-4.62A3 3 0 0 1 5 14v-2a5 5 0 0 1 5-5V5A2.5 2.5 0 0 1 9.5 2Z"
          />
          <path
            d="M14.5 2A2.5 2.5 0 0 0 12 4.5v15a2.5 2.5 0 0 0 4.96-.46 2.5 2.5 0 0 0 1.064-4.62A3 3 0 0 0 19 14v-2a5 5 0 0 0-5-5V5A2.5 2.5 0 0 0 14.5 2Z"
          />
        </svg>
      </div>
      <span class="logo-text">VR-Sync</span>
    </div>
    <div class="header-right">
      <span class="image-count"
        >{images.length} image{images.length !== 1 ? 's' : ''}{hasMore
          ? '+'
          : ''}</span
      >
      <button
        class="upload-btn"
        onclick={() => fileInput?.click()}
        title="Upload images (or drop / paste them anywhere)"
      >
        {@render icon('upload')} Upload
      </button>
    </div>
  </div>
</header>

<main class="main">
  <!-- Query Panel -->
  <section class="query-panel">
    <div class="panel-header">
      <div class="panel-label">
        <svg
          width="13"
          height="13"
          viewBox="0 0 24 24"
          fill="none"
          stroke="currentColor"
          stroke-width="2"
          stroke-linecap="round"
          stroke-linejoin="round"
        >
          <polyline points="16 18 22 12 16 6" /><polyline
            points="8 6 2 12 8 18"
          />
        </svg>
        Query
      </div>
      <div class="sync-indicator" data-status={syncStatus}>
        <span class="sync-dot {syncStatus}"></span>
        <span class="sync-label">
          {syncStatus === 'syncing'
            ? 'Syncing…'
            : syncStatus === 'done'
              ? 'Synced'
              : syncStatus === 'error'
                ? 'Error'
                : 'Ready'}
        </span>
      </div>
    </div>
    <textarea
      value={query}
      oninput={handleInput}
      rows={5}
      placeholder="Type your query… auto-synced after 500ms"
      class="query-textarea"></textarea>
    <div class="textarea-footer">
      <span class="char-count">{charCount} chars</span>
      {#if charCount > 0}
        <button class="clear-btn" onclick={clearQuery}>
          <svg
            width="11"
            height="11"
            viewBox="0 0 24 24"
            fill="none"
            stroke="currentColor"
            stroke-width="2.5"
            stroke-linecap="round"
            stroke-linejoin="round"
          >
            <line x1="18" y1="6" x2="6" y2="18" /><line
              x1="6"
              y1="6"
              x2="18"
              y2="18"
            />
          </svg>
          Clear
        </button>
      {/if}
    </div>
  </section>

  <!-- Gallery -->
  <section class="gallery-section">
    <h2 class="gallery-title">Gallery</h2>
    {#if images.length === 0 && !loadingMore}
      <div class="empty-state">
        <div class="empty-icon">
          <svg
            width="32"
            height="32"
            viewBox="0 0 24 24"
            fill="none"
            stroke="currentColor"
            stroke-width="1.5"
            stroke-linecap="round"
            stroke-linejoin="round"
          >
            <rect x="3" y="3" width="18" height="18" rx="2" /><circle
              cx="8.5"
              cy="8.5"
              r="1.5"
            /><path d="m21 15-5-5L5 21" />
          </svg>
        </div>
        <p class="empty-title">No images found</p>
        <p class="empty-sub">
          Images returned from <code>/images</code> will appear here
        </p>
        <button class="upload-btn" onclick={() => fileInput?.click()}
          >{@render icon('upload')} Upload images</button
        >
      </div>
    {:else}
      <div class="gallery-grid">
        {#each images as img, i (img.src)}
          {@const th = thumbInfo(img)}
          <!-- svelte-ignore a11y_click_events_have_key_events a11y_no_noninteractive_element_interactions -->
          <div
            class="gallery-item"
            role="button"
            tabindex="0"
            onclick={() => openEditor(img)}
            onkeydown={(e) =>
              e.target === e.currentTarget &&
              e.key === 'Enter' &&
              !editorOpen &&
              openEditor(img)}
            style="animation-delay:{Math.min(i, 12) * 40}ms"
          >
            {#if loadStates[img.src] === 'loading'}
              <div class="img-skeleton"></div>
            {:else if loadStates[img.src] === 'error'}
              <div class="img-error">
                <svg
                  width="18"
                  height="18"
                  viewBox="0 0 24 24"
                  fill="none"
                  stroke="currentColor"
                  stroke-width="1.5"
                  ><circle cx="12" cy="12" r="10" /><line
                    x1="12"
                    y1="8"
                    x2="12"
                    y2="12"
                  /><line x1="12" y1="16" x2="12.01" y2="16" /></svg
                >
                <span>Failed</span>
              </div>
            {/if}
            <!-- Saved edits are previewed with CSS only (no re-render), so the grid stays fast -->
            <div class="th-box" style={th.box}>
              <div class="th-photo" style={th.photo}>
                <img
                  src={img.thumb}
                  alt={img.name}
                  class="gallery-img"
                  class:loaded={loadStates[img.src] === 'loaded'}
                  style={th.pic}
                  onload={(e) => {
                    const t = e.currentTarget as HTMLImageElement;
                    if (t.naturalWidth)
                      thumbDims.set(img.src, {
                        w: t.naturalWidth,
                        h: t.naturalHeight,
                      });
                    onLoad(img.src);
                  }}
                  onerror={(e) => onThumbError(e, img)}
                  loading="lazy"
                />
                {#if th.temp}<span
                    class="th-ov"
                    style="background:{th.temp};mix-blend-mode:multiply"
                  ></span>{/if}
                {#if th.vig}<span class="th-ov" style="background:{th.vig}"
                  ></span>{/if}
              </div>
            </div>
            {#if img.date}
              <div class="date-badge">{formatDate(img.date)}</div>
            {/if}
            {#if img.resolution}
              <div class="res-badge">{img.resolution}</div>
            {/if}
            {#if allEdits[img.src] && isEdited(allEdits[img.src])}
              <div class="edited-badge">edited</div>
            {/if}
            <div class="gallery-overlay">
              <div class="overlay-actions">
                <div class="overlay-icon">
                  <svg
                    width="15"
                    height="15"
                    viewBox="0 0 24 24"
                    fill="none"
                    stroke="currentColor"
                    stroke-width="2"
                    stroke-linecap="round"
                    stroke-linejoin="round"
                  >
                    <path
                      d="M11 4H4a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h14a2 2 0 0 0 2-2v-7"
                    />
                    <path
                      d="M18.5 2.5a2.121 2.121 0 0 1 3 3L12 15l-4 1 1-4 9.5-9.5z"
                    />
                  </svg>
                </div>
                <button
                  class="overlay-icon dl-btn"
                  title="Download"
                  onclick={(e) => download(img, e)}
                >
                  <svg
                    width="15"
                    height="15"
                    viewBox="0 0 24 24"
                    fill="none"
                    stroke="currentColor"
                    stroke-width="2"
                    stroke-linecap="round"
                    stroke-linejoin="round"
                  >
                    <path
                      d="M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4"
                    /><polyline points="7 10 12 15 17 10" /><line
                      x1="12"
                      y1="15"
                      x2="12"
                      y2="3"
                    />
                  </svg>
                </button>
                <button
                  class="overlay-icon del-btn"
                  title="Delete"
                  onclick={(e) => {
                    e.stopPropagation();
                    askDelete(img);
                  }}
                >
                  <svg
                    width="15"
                    height="15"
                    viewBox="0 0 24 24"
                    fill="none"
                    stroke="currentColor"
                    stroke-width="2"
                    stroke-linecap="round"
                    stroke-linejoin="round"
                  >
                    <polyline points="3 6 5 6 21 6" /><path
                      d="M19 6l-1 14a2 2 0 0 1-2 2H8a2 2 0 0 1-2-2L5 6"
                    />
                    <path d="M10 11v6" /><path d="M14 11v6" /><path
                      d="M9 6V4h6v2"
                    />
                  </svg>
                </button>
              </div>
            </div>
          </div>
        {/each}
      </div>
      <div bind:this={sentinel} class="sentinel">
        {#if loadingMore}
          <div class="load-spinner">
            <div class="spinner"></div>
            <span>Loading more…</span>
          </div>
        {:else if !hasMore && images.length > 0}
          <p class="end-label">All {images.length} images loaded</p>
        {/if}
      </div>
    {/if}
  </section>
</main>

<!-- ═══════════════════════════════ EDITOR ════════════════════════════════════ -->
{#if editorOpen && editorImage}
  <div
    class="editor-backdrop"
    role="dialog"
    aria-modal="true"
    aria-label="Image editor"
  >
    <!-- ── Canvas area ── -->
    <div class="editor-canvas" class:crop-mode={cropMode}>
      <!-- Top bar -->
      <div class="editor-topbar">
        <button class="ed-top-btn" onclick={closeEditor} title="Close (Esc)">
          {@render icon('x')}<span class="btn-label">Close</span>
        </button>

        <div class="ed-nav">
          <button
            class="ed-icon-btn"
            onclick={() => navigate(-1)}
            disabled={!hasPrev || cropMode}
            title="Previous (←)"
            aria-label="Previous image">{@render icon('left', 16)}</button
          >
          <span class="ed-counter"
            >{editorIndex + 1} / {images.length}{hasMore ? '+' : ''}</span
          >
          <button
            class="ed-icon-btn"
            onclick={() => navigate(1)}
            disabled={!hasNext || cropMode}
            title="Next (→)"
            aria-label="Next image">{@render icon('right', 16)}</button
          >
        </div>

        <div class="ed-title-block">
          <span class="ed-filename"
            >{editorImage.name.replace(/^VRChat_/, '')}</span
          >
          {#if editorImage.date}
            <span class="ed-date">{formatDate(editorImage.date)}</span>
          {/if}
        </div>

        <div class="ed-top-right">
          {#if saveLabel}
            <span class="ed-autosave-tag">{saveLabel}</span>
          {/if}
          <button
            class="ed-icon-btn"
            onclick={undo}
            disabled={!canUndo}
            title="Undo (Ctrl+Z)"
            aria-label="Undo"
          >
            {@render icon('undo', 15)}
          </button>
          <button
            class="ed-icon-btn"
            onclick={redo}
            disabled={!canRedo}
            title="Redo (Ctrl+Shift+Z)"
            aria-label="Redo"
          >
            {@render icon('redo', 15)}
          </button>
          <button
            class="ed-top-btn"
            class:tb-active={showOriginal}
            disabled={cropMode || !editorHasEdits}
            onpointerdown={() => holdCompare(true)}
            onpointerup={() => holdCompare(false)}
            onpointerleave={() => holdCompare(false)}
            onpointercancel={() => holdCompare(false)}
            title="Hold to compare with the original (O)"
          >
            {@render icon('eye')}<span class="btn-label">Original</span>
          </button>
          <button
            class="ed-top-btn"
            disabled={exporting}
            onclick={(e) => download(editorImage!, e, edit)}
            title="Download (Ctrl+D)"
          >
            {@render icon('download')}<span class="btn-label"
              >{exporting ? 'Exporting…' : 'Download'}</span
            >
          </button>
          <button
            class="ed-icon-btn ed-danger"
            onclick={() => askDelete(editorImage!)}
            title="Delete (Del)"
            aria-label="Delete image"
          >
            {@render icon('trash', 15)}
          </button>
          <button
            class="ed-top-btn"
            onclick={() => (sidebarOpen = !sidebarOpen)}
            title="Toggle panel (P)"
          >
            {@render icon(sidebarOpen ? 'panelOpen' : 'panelClosed')}<span
              class="btn-label"
              >{sidebarOpen ? 'Hide panel' : 'Show panel'}</span
            >
          </button>
        </div>
      </div>

      <!-- Stage -->
      <div
        class="canvas-stage"
        class:can-pan={!cropMode && !!layout && !(markupActive && !spaceDown)}
        class:marking={markupActive && !spaceDown}
        data-tool={markupActive ? markTool : undefined}
        class:panning
        bind:this={stageEl}
        bind:clientWidth={stageW}
        bind:clientHeight={stageH}
        use:wheelAction
        onpointerdown={onStageDown}
        onpointermove={onStageMove}
        onpointerup={onStageUp}
        onpointercancel={onStageUp}
        onpointerleave={() => (hoverPt = null)}
        onclick={onStageClick}
        ondblclick={onStageDblClick}
        role="presentation"
      >
        {#if layout}
          <!-- One wrapper carries zoom + pan: a wheel tick only changes this transform. -->
          <div
            class="frame"
            bind:this={frameEl}
            style="width:{layout.dispW}px;height:{layout.dispH}px;transform:translate({view.panX}px,{view.panY}px) scale({view.zoom});"
          >
            {#if !cropApplied}
              <img
                src={editorImage.src}
                alt={editorImage.name}
                class="photo"
                class:xform-anim={animateXform}
                draggable="false"
                style="{photoStyle}{regionAnnos.length && regionDrawn
                  ? 'visibility:hidden;'
                  : ''}"
              />
            {/if}
            {#if cropApplied || regionAnnos.length}
              <canvas
                bind:this={cropCanvas}
                class="photo"
                class:xform-anim={animateXform}
                style={photoStyle}
              ></canvas>
            {/if}
            {#if tempCol}
              <div
                class="fx"
                style="background:{tempCol};mix-blend-mode:multiply"
              ></div>
            {/if}
            {#if vigBg}
              <div class="fx" style="background:{vigBg}"></div>
            {/if}
            {#if markView && natSize && layout && (annoGeoms.length || selGeom)}
              <svg
                class="markup-layer"
                class:xform-anim={animateXform}
                style={boxStyle}
                viewBox="{markView.sx} {markView.sy} {markView.sw} {markView.sh}"
                preserveAspectRatio="none"
                aria-hidden="true"
              >
                {#each annoGeoms as g (g.a.id)}
                  {#if isRegion(g.a)}
                    <!-- painted into the photo canvas -->
                  {:else if g.a.kind === 'text'}
                    {#each g.lines as ln, i (i)}
                      <text
                        x={ln.x}
                        y={ln.y}
                        font-size={g.sw}
                        font-weight={g.a.bold ? 700 : 400}
                        font-family={ANNO_FONT}
                        fill={g.a.color}
                        stroke={g.a.outline ? outlineColor(g.a.color) : 'none'}
                        stroke-width={g.sw * 0.14}
                        stroke-linejoin="round"
                        paint-order="stroke"
                        style="white-space:pre">{ln.s}</text
                      >
                    {/each}
                  {:else}
                    {#if g.fill}
                      <path
                        d={g.fill}
                        fill={g.a.color}
                        fill-opacity={g.a.fill === 1 ? 0.3 : 1}
                      />
                    {/if}
                    {#if g.stroke}
                      <path
                        d={g.stroke}
                        fill="none"
                        stroke={g.a.color}
                        stroke-width={g.sw}
                        stroke-linecap="round"
                        stroke-linejoin="round"
                      />
                    {/if}
                    {#if g.head}<path d={g.head} fill={g.a.color} />{/if}
                  {/if}
                {/each}
                {#if selGeom && markupActive}
                  {@const px = markView.sw / (layout.imgW * view.zoom)}
                  <rect
                    x={selGeom.box.x0 - 3 * px}
                    y={selGeom.box.y0 - 3 * px}
                    width={selGeom.box.x1 - selGeom.box.x0 + 6 * px}
                    height={selGeom.box.y1 - selGeom.box.y0 + 6 * px}
                    fill="none"
                    stroke="#4d8dff"
                    stroke-width={1.5 * px}
                    stroke-dasharray="{5 * px} {4 * px}"
                  />
                {/if}
              </svg>
            {/if}
          </div>

          {#if hoverPt && markupActive && !spaceDown}
            <div
              class="brush-ring"
              class:ring-region={markTool === 'blur' || markTool === 'pixel'}
              style="left:{hoverPt.x}px;top:{hoverPt.y}px;width:{ringPx}px;height:{ringPx}px"
            ></div>
          {/if}

          <!-- Crop overlay: same box as the frame but NOT scaled, so handles keep their size at any zoom -->
          {#if cropMode}
            <div
              class="crop-overlay"
              bind:this={overlayEl}
              style="width:{layout.dispW * view.zoom}px;height:{layout.dispH *
                view.zoom}px;transform:translate(-50%,-50%) translate({view.panX}px,{view.panY}px);cursor:{cropCursor};"
              onpointerdown={onCropDown}
              onpointermove={onCropMove}
              onpointerup={onCropUp}
              onpointercancel={onCropUp}
              role="presentation"
            >
              {#if cropDraft}
                <div
                  class="crop-rect"
                  style="left:{cropDraft.x}%;top:{cropDraft.y}%;width:{cropDraft.w}%;height:{cropDraft.h}%"
                >
                  <div class="rof h1"></div>
                  <div class="rof h2"></div>
                  <div class="rof v1"></div>
                  <div class="rof v2"></div>
                  <div class="ch ch-tl"></div>
                  <div class="ch ch-t"></div>
                  <div class="ch ch-tr"></div>
                  <div class="ch ch-r"></div>
                  <div class="ch ch-br"></div>
                  <div class="ch ch-b"></div>
                  <div class="ch ch-bl"></div>
                  <div class="ch ch-l"></div>
                </div>
              {/if}
            </div>
          {/if}
        {:else if loadError}
          <div class="stage-msg">Couldn't load this image</div>
        {:else}
          <div class="stage-msg"><div class="spinner"></div></div>
        {/if}

        <!-- Prev / next -->
        {#if !cropMode}
          {#if hasPrev}
            <button
              class="stage-nav prev stage-ui"
              onclick={() => navigate(-1)}
              title="Previous (←)"
              aria-label="Previous image"
            >
              {@render icon('left', 22)}
            </button>
          {/if}
          {#if hasNext}
            <button
              class="stage-nav next stage-ui"
              onclick={() => navigate(1)}
              title="Next (→)"
              aria-label="Next image"
            >
              {@render icon('right', 22)}
            </button>
          {/if}
        {/if}

        {#if showOriginal}
          <div class="stage-badge stage-ui">Original</div>
        {/if}

        <!-- Crop mode bar -->
        {#if cropMode}
          <div class="crop-bar stage-ui">
            <span class="crop-hint"
              >Drag to select · Enter apply · Esc cancel</span
            >
            <button
              class="crop-btn apply"
              onclick={applyCrop}
              disabled={!cropDraft || cropDraft.w < 0.5 || cropDraft.h < 0.5}
              >Apply</button
            >
            <button class="crop-btn cancel" onclick={cancelCrop}>Cancel</button>
          </div>
        {/if}

        <!-- Active crop indicator -->
        {#if edit.crop && !cropMode && natSize && !showOriginal}
          {@const cp = cropPixels(edit.crop, natSize.w, natSize.h)}
          <div class="crop-active-bar stage-ui">
            <span class="crop-active-label">
              {@render icon('crop', 11)}
              Cropped {cp.sw}×{cp.sh}
            </span>
            <button class="crop-reset-btn" onclick={resetCrop}
              >✕ Reset crop</button
            >
          </div>
        {/if}

        <button
          class="stage-chip zoom-chip stage-ui"
          onclick={fitView}
          title="Fit to window (0)">{zoomPct}%</button
        >
        {#if editorImage.resolution}
          <div class="stage-chip res-chip">{editorImage.resolution}</div>
        {/if}
      </div>
    </div>

    <!-- ── Sidebar ── -->
    {#if sidebarOpen}
      <aside class="tool-panel">
        <div class="tp-header">
          <span class="tp-title">Tools</span>
          <span class="tp-keys"
            ><kbd>←</kbd><kbd>→</kbd> browse · <kbd>r</kbd> rotate ·
            <kbd>c</kbd>
            crop · <kbd>o</kbd> original · <kbd>0</kbd> fit</span
          >
        </div>

        <div class="tp-tabs" role="tablist" aria-label="Tool groups">
          {#each TABS as t (t.id)}
            <button
              class="tp-tab"
              class:active={tab === t.id}
              role="tab"
              aria-selected={tab === t.id}
              onclick={() => {
                tab = t.id;
                if (t.id !== 'markup') selectedId = null;
              }}>{t.label}</button
            >
          {/each}
        </div>

        <div class="tp-body">
          {#if tab === 'adjust'}
            <!-- Transform -->
            <div class="tp-section">
              <div class="tp-section-label">Transform</div>
              <div class="tp-row">
                <button
                  class="tb"
                  onclick={() => rotate(-90)}
                  disabled={cropMode}>{@render icon('ccw')} CCW</button
                >
                <button
                  class="tb"
                  onclick={() => rotate(90)}
                  disabled={cropMode}>{@render icon('cw')} CW</button
                >
                <button
                  class="tb"
                  class:tb-active={edit.flipH}
                  onclick={toggleFlipH}
                  disabled={cropMode}>⇔ Flip H</button
                >
                <button
                  class="tb"
                  class:tb-active={edit.flipV}
                  onclick={toggleFlipV}
                  disabled={cropMode}>⇕ Flip V</button
                >
              </div>
              {#if edit.rotation !== 0 || edit.flipH || edit.flipV}
                <div class="tp-chip">
                  {edit.rotation}°{edit.flipH ? ' ⇔' : ''}{edit.flipV
                    ? ' ⇕'
                    : ''}
                </div>
              {/if}
            </div>

            <!-- Crop -->
            <div class="tp-section">
              <div class="tp-section-label">Crop</div>
              <div class="tp-row">
                <button
                  class="tb tb-wide"
                  class:tb-active={cropMode}
                  onclick={() => (cropMode ? cancelCrop() : enterCropMode())}
                >
                  {@render icon('crop')}
                  {cropMode ? 'Cancel crop' : edit.crop ? 'Edit crop' : 'Crop'}
                </button>
                {#if edit.crop || cropMode}
                  <button class="tb tb-danger" onclick={resetCrop}
                    >✕ Reset</button
                  >
                {/if}
              </div>
              <div class="chip-row">
                {#each RATIOS as r (r.label)}
                  <button
                    class="chip"
                    class:chip-active={cropMode && ratioActive(r.value)}
                    onclick={() => setRatio(r.value)}
                  >
                    {r.label}
                  </button>
                {/each}
              </div>
              {#if cropMode}
                <div class="tp-row" style="margin-top:0.5rem">
                  <button
                    class="tb tb-wide tb-primary"
                    onclick={applyCrop}
                    disabled={!cropDraft ||
                      cropDraft.w < 0.5 ||
                      cropDraft.h < 0.5}>Apply crop</button
                  >
                </div>
              {/if}
              {#if edit.crop && !cropMode && natSize}
                {@const cp = cropPixels(edit.crop, natSize.w, natSize.h)}
                <div class="tp-chip">Active · {cp.sw}×{cp.sh}px</div>
              {/if}
            </div>

            <!-- Presets -->
            <div class="tp-section">
              <div class="tp-section-label">Presets</div>
              <div class="preset-grid">
                {#each PRESETS as p (p.name)}
                  {@const pe = presetEdit(p)}
                  {@const pt = tempColor(pe.temperature, pe.tint)}
                  {@const pv = vignetteBg(pe.vignette)}
                  <button
                    class="preset"
                    class:active={presetActive(p)}
                    onclick={() => applyPreset(p)}
                    title={p.name}
                  >
                    <span class="preset-thumb">
                      <img
                        src={editorImage.thumb}
                        alt=""
                        draggable="false"
                        style="filter:{editToFilter(pe, null)}"
                        onerror={(e) => {
                          const el = e.currentTarget as HTMLImageElement;
                          if (!el.dataset.fb) {
                            el.dataset.fb = '1';
                            el.src = editorImage!.src;
                          }
                        }}
                      />
                      {#if pt}<span
                          class="ov"
                          style="background:{pt};mix-blend-mode:multiply"
                        ></span>{/if}
                      {#if pv}<span class="ov" style="background:{pv}"
                        ></span>{/if}
                    </span>
                    <span class="preset-name">{p.name}</span>
                  </button>
                {/each}
              </div>
            </div>

            <!-- Adjustments -->
            <div class="tp-section">
              <div class="tp-section-label"><span>Colour</span></div>
              {#each adjGroup('adjust') as adj (adj.key)}
                {@render slider(adj)}
              {/each}
              <label class="toggle-row">
                <span>Invert</span>
                <input
                  type="checkbox"
                  checked={edit.invert}
                  onchange={(e) => update({ invert: e.currentTarget.checked })}
                />
              </label>
            </div>

            <!-- View -->
            <div class="tp-section">
              <div class="tp-section-label"><span>View</span></div>
              {@render scrub(
                'Zoom',
                Math.log2(view.zoom),
                Math.log2(ZOOM_MIN),
                Math.log2(ZOOM_MAX),
                0.01,
                0,
                (v) => {
                  stopZoomAnim();
                  zoomAt(2 ** v, 0, 0);
                  zoomTarget = view.zoom;
                },
                `${zoomPct}%`,
              )}
              <div class="tp-row" style="margin-top:0.5rem">
                <button
                  class="tb"
                  onclick={() => zoomBy(0.8)}
                  aria-label="Zoom out"
                  title="Zoom out (-)">{@render icon('zoomOut')}</button
                >
                <button class="tb tb-wide" onclick={fitView} title="Fit (0)"
                  >{@render icon('fit')} Fit</button
                >
                <button
                  class="tb tb-wide"
                  onclick={oneToOne}
                  title="Actual pixels (1)">1:1</button
                >
                <button
                  class="tb"
                  onclick={() => zoomBy(1.25)}
                  aria-label="Zoom in"
                  title="Zoom in (+)">{@render icon('zoomIn')}</button
                >
              </div>
              <div class="tp-chip">
                Scroll to zoom at cursor · drag to pan · double-click toggles
              </div>
            </div>
          {:else if tab === 'tone'}
            <!-- Histogram -->
            <div class="tp-section">
              <div class="tp-section-label">
                <span>Histogram</span>
                <button
                  class="tp-link"
                  onclick={autoTone}
                  disabled={!histIn}
                  title="Set black / white points and midtones from the histogram"
                  >{@render icon('wand', 12)} Auto tone</button
                >
              </div>
              <svg
                class="hist"
                viewBox="0 0 255 {HIST_H}"
                preserveAspectRatio="none"
                role="img"
                aria-label="Histogram"
              >
                {#if histInPath}<path d={histInPath} class="hist-in" />{/if}
                {#if histOutPaths}
                  <path d={histOutPaths.r} class="hist-r" />
                  <path d={histOutPaths.g} class="hist-g" />
                  <path d={histOutPaths.b} class="hist-b" />
                {/if}
              </svg>
              <div class="tp-chip">
                grey: original · colour: with your edits
              </div>
            </div>

            <div class="tp-section">
              <div class="tp-section-label"><span>Light</span></div>
              {#each adjGroup('tone') as adj (adj.key)}
                {@render slider(adj)}
              {/each}
            </div>

            <div class="tp-section">
              <div class="tp-section-label"><span>Levels</span></div>
              {#each adjGroup('levels') as adj (adj.key)}
                {@render slider(adj)}
              {/each}
            </div>

            <!-- Curves -->
            <div class="tp-section">
              <div class="tp-section-label">
                <span>Curves</span>
                <button
                  class="tp-link"
                  onclick={resetCurves}
                  disabled={!edit.curves}>Reset</button
                >
              </div>
              <div class="chip-row" style="margin-top:0">
                {#each ['rgb', 'r', 'g', 'b'] as const as c (c)}
                  <button
                    class="chip curve-chan"
                    class:chip-active={curveChan === c}
                    style="--c:{CURVE_COLORS[c]}"
                    onclick={() => (curveChan = c)}
                  >
                    {c === 'rgb' ? 'RGB' : c.toUpperCase()}{edit.curves &&
                    !curveIdentity(edit.curves[c])
                      ? ' •'
                      : ''}
                  </button>
                {/each}
              </div>
              <!-- svelte-ignore a11y_no_static_element_interactions -->
              <svg
                class="curve"
                bind:this={curveEl}
                viewBox="{-CURVE_PAD} {-CURVE_PAD} {CURVE_VB} {CURVE_VB}"
                onpointerdown={onCurveDown}
                onpointermove={onCurveMove}
                onpointerup={onCurveUp}
                onpointercancel={onCurveUp}
                ondblclick={onCurveDbl}
                role="application"
                aria-label="Tone curve editor"
              >
                <rect x="0" y="0" width="255" height="255" class="curve-bg" />
                {#if histInPath}
                  <path
                    d={histInPath}
                    class="hist-in"
                    transform="translate(0 {255 - 255}) scale(1 {255 / HIST_H})"
                  />
                {/if}
                {#each [64, 128, 192] as g (g)}
                  <line x1={g} y1="0" x2={g} y2="255" class="curve-grid" />
                  <line x1="0" y1={g} x2="255" y2={g} class="curve-grid" />
                {/each}
                <line x1="0" y1="255" x2="255" y2="0" class="curve-diag" />
                <polyline
                  points={curveLine}
                  fill="none"
                  stroke={CURVE_COLORS[curveChan]}
                  stroke-width="2"
                  stroke-linejoin="round"
                />
                {#each curvePts as p, i (i)}
                  <circle
                    cx={p[0]}
                    cy={255 - p[1]}
                    r="5"
                    class="curve-pt"
                    style="stroke:{CURVE_COLORS[curveChan]}"
                  />
                {/each}
              </svg>
              <div class="chip-row">
                {#each CURVE_PRESETS as cp (cp.name)}
                  <button class="chip" onclick={() => applyCurvePreset(cp.pts)}
                    >{cp.name}</button
                  >
                {/each}
              </div>
              <div class="tp-chip">
                Click to add a point · drag to move · double-click to remove
              </div>
            </div>
          {:else if tab === 'effects'}
            <div class="tp-section">
              <div class="tp-section-label">
                <span>Detail &amp; effects</span>
              </div>
              {#each adjGroup('effects') as adj (adj.key)}
                {@render slider(adj)}
              {/each}
              <div class="tp-chip">
                Sharpen / clarity / blur / grain scale with the image, so the
                export matches the preview.
              </div>
            </div>
          {:else}
            <!-- Markup -->
            <div class="tp-section">
              <div class="tp-section-label"><span>Tools</span></div>
              <div class="tool-grid">
                {#each MARK_TOOLS as t (t.id)}
                  <button
                    class="tool-btn"
                    class:tb-active={markTool === t.id}
                    title="{t.label} ({t.key})"
                    onclick={() => chooseTool(t.id)}
                  >
                    {@render icon(t.id, 16)}<span>{t.label}</span>
                  </button>
                {/each}
              </div>
              <div class="tp-chip">
                {#if markTool === 'select'}
                  Click an object to select · drag to move · arrows nudge · Del
                  removes
                {:else if markTool === 'text'}
                  Click the image to place text
                {:else if markTool === 'blur' || markTool === 'pixel'}
                  Paint over the area to {markTool === 'blur'
                    ? 'blur'
                    : 'pixelate'} it · hold Space to pan
                {:else}
                  Drag on the image · Shift constrains · hold Space to pan
                {/if}
              </div>
            </div>

            <div class="tp-section">
              <div class="tp-section-label">
                <span
                  >{regionMode ? 'Brush' : 'Style'}{selAnno
                    ? ' · selected'
                    : ''}</span
                >
              </div>
              {#if !regionMode}
                <div class="swatches">
                  {#each MARK_COLORS as c (c)}
                    <button
                      class="swatch"
                      class:sel={(
                        selAnno?.color ?? markStyle.color
                      ).toLowerCase() === c}
                      style="background:{c}"
                      aria-label="Colour {c}"
                      onclick={() => pickColor(c)}
                    ></button>
                  {/each}
                  <input
                    type="color"
                    class="swatch-input"
                    value={selAnno?.color ?? markStyle.color}
                    oninput={(e) => pickColor(e.currentTarget.value)}
                    aria-label="Custom colour"
                  />
                </div>
              {/if}
              {@render scrub(
                textMode ? 'Font size' : regionMode ? 'Brush size' : 'Stroke',
                curSize,
                regionMode ? 0.5 : 0.2,
                sizeMax,
                regionMode ? 0.5 : 0.1,
                textMode ? 5 : regionMode ? 6 : 1,
                (v) => setMarkSize(v),
                curSize.toFixed(1),
              )}
              {#if regionMode}
                {@render scrub(
                  'Strength',
                  selAnno?.amount ?? markStyle.amount,
                  0,
                  100,
                  1,
                  50,
                  (v) => setMarkRegion('amount', v),
                  String(Math.round(selAnno?.amount ?? markStyle.amount)),
                )}
                {@render scrub(
                  'Softness',
                  selAnno?.soft ?? markStyle.soft,
                  0,
                  100,
                  1,
                  40,
                  (v) => setMarkRegion('soft', v),
                  String(Math.round(selAnno?.soft ?? markStyle.soft)),
                )}
              {/if}
              {#if selAnno ? selAnno.kind === 'rect' || selAnno.kind === 'ellipse' : markTool === 'rect' || markTool === 'ellipse'}
                <div class="chip-row">
                  <span class="chip-label">Fill</span>
                  {#each [[0, 'None'], [1, 'Tint'], [2, 'Solid']] as const as [f, label] (f)}
                    <button
                      class="chip"
                      class:chip-active={(selAnno?.fill ?? markStyle.fill) ===
                        f}
                      onclick={() => setMarkFill(f)}>{label}</button
                    >
                  {/each}
                </div>
              {/if}
              {#if selAnno ? selAnno.kind === 'text' : markTool === 'text'}
                <label class="toggle-row" style="margin-top:0.4rem">
                  <span>Bold</span>
                  <input
                    type="checkbox"
                    checked={selAnno?.bold ?? markStyle.bold}
                    onchange={(e) => {
                      markStyle.bold = e.currentTarget.checked;
                      setAnnoProp({ bold: e.currentTarget.checked });
                    }}
                  />
                </label>
                <label class="toggle-row" style="margin-top:0.3rem">
                  <span>Outline for contrast</span>
                  <input
                    type="checkbox"
                    checked={selAnno?.outline ?? markStyle.outline}
                    onchange={(e) => {
                      markStyle.outline = e.currentTarget.checked;
                      setAnnoProp({ outline: e.currentTarget.checked });
                    }}
                  />
                </label>
              {/if}
            </div>

            {#if selAnno?.kind === 'text'}
              <div class="tp-section">
                <div class="tp-section-label"><span>Text</span></div>
                <textarea
                  class="mark-text"
                  rows="3"
                  bind:this={textInput}
                  value={selAnno.text}
                  oninput={(e) =>
                    setAnnoProp({ text: e.currentTarget.value }, 'atext')}
                ></textarea>
              </div>
            {/if}

            <div class="tp-section">
              <div class="tp-section-label">
                <span>Layers ({edit.annotations.length})</span>
                <button
                  class="tp-link"
                  disabled={!edit.annotations.length}
                  onclick={() => {
                    setAnnos([]);
                    selectedId = null;
                  }}>Clear all</button
                >
              </div>
              {#if edit.annotations.length === 0}
                <div class="tp-chip">Nothing drawn yet.</div>
              {:else}
                <div class="layer-list">
                  {#each [...edit.annotations].reverse() as a (a.id)}
                    <div class="layer" class:sel={a.id === selectedId}>
                      <button
                        class="layer-main"
                        onclick={() => {
                          selectedId = a.id;
                          markTool = 'select';
                        }}
                      >
                        <span class="layer-dot" style="background:{a.color}"
                        ></span>
                        <span class="layer-name">{annoLabel(a)}</span>
                      </button>
                      <button
                        class="up-icon"
                        title="Delete"
                        aria-label="Delete layer"
                        onclick={() => {
                          setAnnos(
                            edit.annotations.filter((x) => x.id !== a.id),
                          );
                          if (selectedId === a.id) selectedId = null;
                        }}>✕</button
                      >
                    </div>
                  {/each}
                </div>
              {/if}
            </div>
          {/if}
        </div>

        <div class="tp-footer">
          <div class="tf-row">
            <button class="tf-btn" onclick={resetAll} disabled={!editorHasEdits}
              >Reset all</button
            >
            <label class="fmt">
              <span>Export</span>
              <select
                bind:value={exportFormat}
                onchange={(e) => e.currentTarget.blur()}
              >
                <option value="png">PNG</option>
                <option value="jpeg">JPEG</option>
                <option value="webp">WebP</option>
              </select>
            </label>
          </div>
          <div class="tf-row">
            <label class="fmt fmt-left">
              <span>Size</span>
              <select
                bind:value={exportScale}
                onchange={(e) => e.currentTarget.blur()}
              >
                <option value={100}>100%</option>
                <option value={75}>75%</option>
                <option value={50}>50%</option>
                <option value={25}>25%</option>
              </select>
            </label>
            {#if exportFormat !== 'png'}
              <div class="tf-quality">
                {@render scrub(
                  'Quality',
                  exportQuality,
                  50,
                  100,
                  1,
                  92,
                  (v) => {
                    exportQuality = v;
                  },
                  String(exportQuality),
                )}
              </div>
            {/if}
            <button
              class="tf-btn tf-copy"
              disabled={exporting}
              onclick={() => copyImage(editorImage!, edit)}
              title="Copy the edited image to the clipboard"
              >{@render icon('copy', 13)} Copy</button
            >
          </div>
        </div>
      </aside>
    {/if}
  </div>
{/if}

<!-- Upload dialog -->
{#if uploadOpen}
  <div class="dialog-bd upload-bd" role="presentation">
    <div
      class="dialog upload-dialog"
      role="dialog"
      aria-modal="true"
      aria-label="Upload images"
    >
      <div class="up-head">
        <h3 class="dlg-title">Upload images</h3>
        <p class="up-sub">
          Names default to the VRChat pattern (<code>VRChat_date_time_WxH</code
          >) so the gallery can show date &amp; resolution and keep things
          sorted. Edit any name before uploading.
        </p>
      </div>

      <div class="up-list">
        {#each uploads as item (item.id)}
          {@const problem = item.status === 'done' ? '' : nameProblem(item)}
          <div
            class="up-row"
            class:bad={problem || item.status === 'error'}
            class:ok={item.status === 'done'}
          >
            <img class="up-thumb" src={item.preview} alt="" />
            <div class="up-main">
              <div class="up-name">
                <input
                  class="up-input"
                  type="text"
                  bind:value={item.name}
                  disabled={uploading || item.status === 'done'}
                  spellcheck="false"
                  autocomplete="off"
                  aria-label="File name"
                />
                <span class="up-ext">.{item.ext}</span>
                <button
                  class="up-icon"
                  title="Regenerate name"
                  aria-label="Regenerate name"
                  onclick={() => regenerateName(item)}
                  disabled={uploading || item.status === 'done'}>↻</button
                >
              </div>
              <div class="up-meta">
                {item.width ? `${item.width}×${item.height} · ` : ''}{fmtSize(
                  item.file.size,
                )}
                {#if item.status !== 'done' && cleanName(item.name) && cleanName(item.name) !== item.name}<span
                  >
                    · saved as {cleanName(item.name)}.{item.ext}</span
                  >{/if}
                {#if problem}<span class="up-bad"> · {problem}</span>{/if}
                {#if item.status === 'error'}<span class="up-bad">
                    · {item.error}</span
                  >{/if}
                {#if item.status === 'done'}<span class="up-ok">
                    · uploaded</span
                  >{/if}
              </div>
              {#if item.status === 'uploading'}
                <div class="up-bar">
                  <div
                    class="up-bar-fill"
                    style="width:{item.progress * 100}%"
                  ></div>
                </div>
              {/if}
            </div>
            <button
              class="up-icon"
              title="Remove"
              aria-label="Remove"
              onclick={() => removeUpload(item.id)}
              disabled={uploading}>✕</button
            >
          </div>
        {/each}
      </div>

      <div class="dlg-actions up-actions">
        <button
          class="dlg-btn dlg-cancel"
          onclick={() => fileInput?.click()}
          disabled={uploading}>Add more…</button
        >
        <button
          class="dlg-btn dlg-cancel"
          onclick={closeUpload}
          disabled={uploading}>Close</button
        >
        <button
          class="dlg-btn dlg-primary"
          onclick={startUpload}
          disabled={uploading || uploadBlocked}
        >
          {uploading
            ? 'Uploading…'
            : `Upload ${pendingUploads} image${pendingUploads === 1 ? '' : 's'}`}
        </button>
      </div>
    </div>
  </div>
{/if}

<!-- Delete dialog -->
{#if deleteTarget}
  <!-- svelte-ignore a11y_click_events_have_key_events -->
  <div
    class="dialog-bd"
    onclick={() => (deleteTarget = null)}
    role="presentation"
  >
    <!-- svelte-ignore a11y_click_events_have_key_events -->
    <div
      class="dialog"
      role="dialog"
      aria-modal="true"
      tabindex="-1"
      onclick={(e) => e.stopPropagation()}
    >
      <div class="dlg-icon">
        <svg
          width="20"
          height="20"
          viewBox="0 0 24 24"
          fill="none"
          stroke="currentColor"
          stroke-width="1.5"
          ><circle cx="12" cy="12" r="10" /><line
            x1="12"
            y1="8"
            x2="12"
            y2="12"
          /><line x1="12" y1="16" x2="12.01" y2="16" /></svg
        >
      </div>
      <h3 class="dlg-title">Delete image?</h3>
      <p class="dlg-sub">{deleteTarget.name}</p>
      {#if deleteError}<p class="dlg-err">{deleteError}</p>{/if}
      <div class="dlg-actions">
        <button
          class="dlg-btn dlg-cancel"
          onclick={() => (deleteTarget = null)}
          disabled={deleting}>Cancel</button
        >
        <button
          class="dlg-btn dlg-confirm"
          onclick={confirmDelete}
          disabled={deleting}>{deleting ? 'Deleting…' : 'Delete'}</button
        >
      </div>
    </div>
  </div>
{/if}

{#if dragDepth > 0 && !editorOpen}
  <div class="drop-overlay">
    <div class="drop-card">
      {@render icon('upload', 28)}
      <strong>Drop images to upload</strong>
      <span>PNG · JPEG · WebP · GIF, up to {MAX_UPLOAD >> 20} MB each</span>
    </div>
  </div>
{/if}

{#if toast}
  <div class="toast" role="status">{toast}</div>
{/if}

<style>
  /* ── Reset / base ─────────────────────────────────────────────────────────── */
  @keyframes fadeUp {
    from {
      opacity: 0;
      transform: translateY(6px);
    }
    to {
      opacity: 1;
      transform: none;
    }
  }
  @keyframes shimmer {
    0% {
      background-position: 200% 0;
    }
    100% {
      background-position: -200% 0;
    }
  }
  @keyframes spin {
    to {
      transform: rotate(360deg);
    }
  }
  @keyframes fadein {
    from {
      opacity: 0;
    }
    to {
      opacity: 1;
    }
  }

  /* ── Header ──────────────────────────────────────────────────────────────── */
  .header {
    position: sticky;
    top: 0;
    z-index: 50;
    background: color-mix(in srgb, var(--color-bg) 80%, transparent);
    backdrop-filter: blur(16px);
    border-bottom: 1px solid var(--color-border);
  }
  .header-inner {
    max-width: 1200px;
    margin: 0 auto;
    padding: 0 2rem;
    height: 56px;
    display: flex;
    align-items: center;
    justify-content: space-between;
  }
  .logo {
    display: flex;
    align-items: center;
    gap: 0.625rem;
  }
  .logo-icon {
    width: 32px;
    height: 32px;
    background: var(--color-accent-glow);
    border: 1px solid var(--color-accent);
    border-radius: 8px;
    display: flex;
    align-items: center;
    justify-content: center;
    color: var(--color-accent);
  }
  .logo-text {
    font-size: 0.9375rem;
    font-weight: 600;
    letter-spacing: -0.02em;
  }
  .image-count {
    font-size: 0.75rem;
    color: var(--color-text-muted);
    font-family: var(--font-mono);
  }

  /* ── Main / gallery ──────────────────────────────────────────────────────── */
  .main {
    max-width: 1200px;
    margin: 0 auto;
    padding: 2.5rem 2rem 4rem;
    display: flex;
    flex-direction: column;
    gap: 2.5rem;
  }

  .query-panel {
    background: var(--color-surface);
    border: 1px solid var(--color-border);
    border-radius: 12px;
    overflow: hidden;
  }
  .panel-header {
    display: flex;
    align-items: center;
    justify-content: space-between;
    padding: 0.75rem 1rem;
    border-bottom: 1px solid var(--color-border);
    background: var(--color-surface-2);
  }
  .panel-label {
    display: flex;
    align-items: center;
    gap: 0.5rem;
    font-size: 0.6875rem;
    font-weight: 500;
    letter-spacing: 0.08em;
    text-transform: uppercase;
    color: var(--color-text-muted);
  }
  .sync-indicator {
    display: flex;
    align-items: center;
    gap: 0.375rem;
  }
  .sync-dot {
    width: 7px;
    height: 7px;
    border-radius: 50%;
  }
  .sync-dot.idle {
    background: var(--color-border-hover);
  }
  .sync-dot.syncing {
    background: var(--color-syncing);
    animation: pulse-dot 0.9s ease-in-out infinite;
  }
  .sync-dot.done {
    background: var(--color-success);
  }
  .sync-dot.error {
    background: #f87171;
  }
  .sync-label {
    font-size: 0.6875rem;
    font-family: var(--font-mono);
    color: var(--color-text-muted);
  }
  @keyframes pulse-dot {
    0%,
    100% {
      opacity: 1;
      transform: scale(1);
    }
    50% {
      opacity: 0.4;
      transform: scale(0.7);
    }
  }

  .query-textarea {
    width: 100%;
    background: transparent;
    border: none;
    outline: none;
    resize: none;
    padding: 1rem 1.25rem;
    font-family: var(--font-mono);
    font-size: 0.8125rem;
    line-height: 1.7;
    color: var(--color-text);
    caret-color: var(--color-accent);
    display: block;
  }
  .query-textarea::placeholder {
    color: var(--color-text-muted);
  }
  .textarea-footer {
    display: flex;
    align-items: center;
    justify-content: space-between;
    padding: 0.5rem 1.25rem 0.75rem;
    border-top: 1px solid var(--color-border);
  }
  .char-count {
    font-size: 0.6875rem;
    font-family: var(--font-mono);
    color: var(--color-text-muted);
  }
  .clear-btn {
    display: flex;
    align-items: center;
    gap: 0.3rem;
    font-size: 0.6875rem;
    font-family: var(--font-mono);
    color: var(--color-text-muted);
    background: none;
    border: none;
    cursor: pointer;
    padding: 0.25rem 0.5rem;
    border-radius: 4px;
    transition:
      color 0.15s,
      background 0.15s;
  }
  .clear-btn:hover {
    color: var(--color-text);
    background: var(--color-border);
  }

  .gallery-section {
    display: flex;
    flex-direction: column;
    gap: 1.25rem;
  }
  .gallery-title {
    font-size: 0.6875rem;
    font-weight: 500;
    letter-spacing: 0.08em;
    text-transform: uppercase;
    color: var(--color-text-muted);
    margin: 0;
  }

  .gallery-grid {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(260px, 1fr));
    gap: 1px;
    background: var(--color-border);
    border: 1px solid var(--color-border);
    border-radius: 12px;
    overflow: hidden;
  }
  .gallery-item {
    position: relative;
    background: var(--color-surface);
    aspect-ratio: 16/10;
    overflow: hidden;
    cursor: pointer;
    animation: fadeUp 0.35s ease both;
  }
  .gallery-item:hover .gallery-overlay {
    opacity: 1;
  }
  .th-box {
    position: absolute;
    transition: scale 0.4s ease;
  }
  .gallery-item:hover .th-box {
    scale: 1.04;
  }
  .th-photo {
    position: absolute;
    overflow: hidden;
  }
  .th-ov {
    position: absolute;
    inset: 0;
    pointer-events: none;
  }
  .gallery-img {
    position: absolute;
    display: block;
    opacity: 0;
    transition: opacity 0.3s ease;
  }
  .gallery-img.loaded {
    opacity: 1;
  }

  .img-skeleton {
    position: absolute;
    inset: 0;
    background: linear-gradient(
      90deg,
      var(--color-surface) 25%,
      var(--color-surface-2) 50%,
      var(--color-surface) 75%
    );
    background-size: 200% 100%;
    animation: shimmer 1.5s infinite;
  }
  .img-error {
    position: absolute;
    inset: 0;
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    gap: 0.5rem;
    color: var(--color-text-muted);
    font-size: 0.75rem;
    font-family: var(--font-mono);
  }

  .date-badge {
    position: absolute;
    bottom: 0;
    left: 0;
    right: 0;
    padding: 1.5rem 0.625rem 0.4rem;
    background: linear-gradient(
      to top,
      rgba(0, 0, 0, 0.72) 0%,
      transparent 100%
    );
    font-size: 0.6875rem;
    font-family: var(--font-mono);
    color: rgba(255, 255, 255, 0.85);
    pointer-events: none;
  }
  .res-badge {
    position: absolute;
    top: 0.4rem;
    right: 0.4rem;
    background: rgba(0, 0, 0, 0.55);
    backdrop-filter: blur(4px);
    border: 1px solid rgba(255, 255, 255, 0.1);
    border-radius: 4px;
    padding: 0.1rem 0.35rem;
    font-size: 0.625rem;
    font-family: var(--font-mono);
    color: rgba(255, 255, 255, 0.6);
    pointer-events: none;
  }
  .edited-badge {
    position: absolute;
    top: 0.4rem;
    left: 0.4rem;
    background: color-mix(in srgb, var(--color-accent) 80%, transparent);
    border-radius: 4px;
    padding: 0.1rem 0.4rem;
    font-size: 0.625rem;
    font-family: var(--font-mono);
    color: #fff;
    pointer-events: none;
  }

  .gallery-overlay {
    position: absolute;
    inset: 0;
    background: color-mix(in srgb, var(--color-accent) 15%, #0008);
    display: flex;
    align-items: center;
    justify-content: center;
    opacity: 0;
    transition: opacity 0.2s;
  }
  .overlay-actions {
    display: flex;
    gap: 0.4rem;
  }
  .overlay-icon {
    width: 36px;
    height: 36px;
    background: color-mix(in srgb, var(--color-bg) 55%, transparent);
    border: 1px solid rgba(255, 255, 255, 0.15);
    border-radius: 8px;
    display: flex;
    align-items: center;
    justify-content: center;
    color: #fff;
    backdrop-filter: blur(4px);
    cursor: default;
  }
  .dl-btn,
  .del-btn {
    cursor: pointer;
    padding: 0;
    border: 1px solid rgba(255, 255, 255, 0.15);
    background: color-mix(in srgb, var(--color-bg) 55%, transparent);
    border-radius: 8px;
    transition:
      background 0.15s,
      border-color 0.15s;
  }
  .dl-btn:hover {
    background: color-mix(in srgb, var(--color-accent) 55%, transparent);
    border-color: var(--color-accent);
  }
  .del-btn:hover {
    background: color-mix(in srgb, #ef4444 55%, transparent);
    border-color: #ef4444;
  }

  .sentinel {
    padding: 2rem 0;
    display: flex;
    justify-content: center;
  }
  .load-spinner {
    display: flex;
    align-items: center;
    gap: 0.75rem;
    color: var(--color-text-muted);
    font-size: 0.8125rem;
    font-family: var(--font-mono);
  }
  .spinner {
    width: 18px;
    height: 18px;
    border: 2px solid var(--color-border);
    border-top-color: var(--color-accent);
    border-radius: 50%;
    animation: spin 0.7s linear infinite;
  }
  .end-label {
    font-size: 0.75rem;
    font-family: var(--font-mono);
    color: var(--color-text-muted);
    margin: 0;
  }

  .empty-state {
    padding: 5rem 2rem;
    display: flex;
    flex-direction: column;
    align-items: center;
    text-align: center;
    gap: 0.75rem;
    background: var(--color-surface);
    border: 1px dashed var(--color-border);
    border-radius: 12px;
  }
  .empty-icon {
    width: 56px;
    height: 56px;
    background: var(--color-surface-2);
    border: 1px solid var(--color-border);
    border-radius: 12px;
    display: flex;
    align-items: center;
    justify-content: center;
    color: var(--color-text-muted);
    margin-bottom: 0.5rem;
  }
  .empty-title {
    font-size: 0.9375rem;
    font-weight: 500;
    color: var(--color-text-dim);
    margin: 0;
  }
  .empty-sub {
    font-size: 0.8125rem;
    color: var(--color-text-muted);
    margin: 0;
  }
  .empty-sub code {
    font-family: var(--font-mono);
    font-size: 0.75rem;
    background: var(--color-surface-2);
    padding: 0.1em 0.4em;
    border-radius: 4px;
    border: 1px solid var(--color-border);
  }

  /* ── Header extras ───────────────────────────────────────────────────────── */
  .header-right {
    display: flex;
    align-items: center;
    gap: 1rem;
  }
  .upload-btn {
    display: inline-flex;
    align-items: center;
    gap: 0.4rem;
    padding: 0.35rem 0.75rem;
    border-radius: 8px;
    border: 1px solid var(--color-accent);
    background: var(--color-accent-glow);
    color: var(--color-accent);
    font-size: 0.75rem;
    font-family: var(--font-mono);
    cursor: pointer;
    transition:
      background 0.15s,
      color 0.15s;
  }
  .upload-btn:hover {
    background: var(--color-accent);
    color: #fff;
  }
  .empty-state .upload-btn {
    margin-top: 0.75rem;
  }
  .spinner-lg {
    width: 26px;
    height: 26px;
  }

  /* ══════════════════════════════ EDITOR ══════════════════════════════════════ */
  .editor-backdrop {
    position: fixed;
    inset: 0;
    z-index: 100;
    display: flex;
    background: var(--color-bg);
    animation: fadein 0.15s ease;
  }
  .editor-canvas {
    flex: 1;
    min-width: 0;
    min-height: 0;
    display: flex;
    flex-direction: column;
    background: #0d0e13;
  }

  /* Top bar */
  .editor-topbar {
    height: 48px;
    flex-shrink: 0;
    display: flex;
    align-items: center;
    gap: 0.75rem;
    padding: 0 1rem;
    border-bottom: 1px solid var(--color-border);
    background: var(--color-surface);
  }
  .ed-top-btn,
  .ed-icon-btn {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    gap: 0.35rem;
    border-radius: 6px;
    border: 1px solid var(--color-border);
    background: transparent;
    color: var(--color-text-muted);
    font-size: 0.75rem;
    font-family: var(--font-mono);
    cursor: pointer;
    flex-shrink: 0;
    transition:
      color 0.15s,
      border-color 0.15s,
      background 0.15s;
  }
  .ed-top-btn {
    padding: 0.3rem 0.6rem;
  }
  .ed-icon-btn {
    width: 28px;
    height: 28px;
    padding: 0;
  }
  .ed-top-btn:hover:not(:disabled),
  .ed-icon-btn:hover:not(:disabled) {
    color: var(--color-text);
    border-color: var(--color-border-hover);
    background: var(--color-surface-2);
  }
  .ed-top-btn:disabled,
  .ed-icon-btn:disabled {
    opacity: 0.35;
    cursor: not-allowed;
  }
  .ed-top-btn.tb-active {
    background: color-mix(in srgb, var(--color-accent) 15%, transparent);
    border-color: var(--color-accent);
    color: var(--color-accent);
  }
  .ed-danger:hover:not(:disabled) {
    color: #f87171 !important;
    border-color: #ef4444 !important;
    background: color-mix(in srgb, #ef4444 10%, transparent) !important;
  }
  .ed-nav {
    display: flex;
    align-items: center;
    gap: 0.4rem;
    flex-shrink: 0;
  }
  .ed-counter {
    font-size: 0.6875rem;
    font-family: var(--font-mono);
    color: var(--color-text-dim);
    min-width: 4.5rem;
    text-align: center;
    font-variant-numeric: tabular-nums;
  }
  .ed-title-block {
    display: flex;
    flex-direction: column;
    gap: 0.1rem;
    flex: 1;
    min-width: 0;
    overflow: hidden;
  }
  .ed-filename {
    font-size: 0.75rem;
    font-family: var(--font-mono);
    color: var(--color-text-dim);
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .ed-date {
    font-size: 0.625rem;
    font-family: var(--font-mono);
    color: var(--color-text-muted);
  }
  .ed-top-right {
    display: flex;
    align-items: center;
    gap: 0.4rem;
    flex-shrink: 0;
  }
  .ed-autosave-tag {
    font-size: 0.625rem;
    font-family: var(--font-mono);
    color: var(--color-success);
    background: color-mix(in srgb, var(--color-success) 12%, transparent);
    border: 1px solid color-mix(in srgb, var(--color-success) 30%, transparent);
    border-radius: 4px;
    padding: 0.1rem 0.4rem;
  }

  /* Stage */
  .canvas-stage {
    flex: 1;
    min-height: 0;
    position: relative;
    display: flex;
    align-items: center;
    justify-content: center;
    overflow: hidden;
    touch-action: none;
    user-select: none;
    -webkit-user-select: none;
  }
  .brush-ring {
    box-sizing: border-box;
    position: absolute;
    border-radius: 50%;
    border: 1.5px solid rgba(255, 255, 255, 0.95);
    box-shadow:
      0 0 0 1px rgba(0, 0, 0, 0.55),
      inset 0 0 0 1px rgba(0, 0, 0, 0.35);
    transform: translate(-50%, -50%);
    pointer-events: none;
    z-index: 5;
  }
  .brush-ring.ring-region {
    background: rgba(255, 255, 255, 0.08);
  }
  .canvas-stage.can-pan {
    cursor: grab;
  }
  .canvas-stage.panning {
    cursor: grabbing;
  }
  .stage-msg {
    display: flex;
    align-items: center;
    justify-content: center;
    color: var(--color-text-muted);
    font-family: var(--font-mono);
    font-size: 0.8125rem;
  }

  /* Zoom + pan live on .frame as a single transform — no CSS transition here,
     so rapid wheel ticks never restart an animation. */
  .frame {
    position: relative;
    flex-shrink: 0;
    isolation: isolate;
    transform-origin: center center;
  }
  .photo {
    position: absolute;
    display: block;
    max-width: none;
    max-height: none;
    pointer-events: none;
    user-select: none;
    -webkit-user-drag: none;
    transform-origin: center center;
  }
  /* Only rotate / flip animate (briefly, via a class); filters change instantly. */
  .photo.xform-anim {
    transition: transform 0.25s ease;
  }
  .fx {
    position: absolute;
    inset: 0;
    pointer-events: none;
  }

  /* Crop overlay — same box as the frame but unscaled */
  .crop-overlay {
    position: absolute;
    left: 50%;
    top: 50%;
    z-index: 20;
    touch-action: none;
  }
  .crop-rect {
    position: absolute;
    border: 1.5px solid rgba(255, 255, 255, 0.95);
    box-shadow: 0 0 0 9999px rgba(0, 0, 0, 0.58);
    pointer-events: none;
  }
  .ch {
    position: absolute;
    background: #fff;
    border: 1.5px solid rgba(0, 0, 0, 0.45);
    border-radius: 2px;
    pointer-events: none;
  }
  .ch-tl,
  .ch-tr,
  .ch-bl,
  .ch-br {
    width: 11px;
    height: 11px;
  }
  .ch-tl {
    top: -6px;
    left: -6px;
  }
  .ch-tr {
    top: -6px;
    right: -6px;
  }
  .ch-bl {
    bottom: -6px;
    left: -6px;
  }
  .ch-br {
    bottom: -6px;
    right: -6px;
  }
  .ch-t,
  .ch-b {
    width: 26px;
    height: 8px;
    left: 50%;
    transform: translateX(-50%);
  }
  .ch-l,
  .ch-r {
    width: 8px;
    height: 26px;
    top: 50%;
    transform: translateY(-50%);
  }
  .ch-t {
    top: -5px;
  }
  .ch-b {
    bottom: -5px;
  }
  .ch-l {
    left: -5px;
  }
  .ch-r {
    right: -5px;
  }
  .rof {
    position: absolute;
    background: rgba(255, 255, 255, 0.22);
    pointer-events: none;
  }
  .rof.h1,
  .rof.h2 {
    left: 0;
    right: 0;
    height: 1px;
  }
  .rof.h1 {
    top: 33.33%;
  }
  .rof.h2 {
    top: 66.66%;
  }
  .rof.v1,
  .rof.v2 {
    top: 0;
    bottom: 0;
    width: 1px;
  }
  .rof.v1 {
    left: 33.33%;
  }
  .rof.v2 {
    left: 66.66%;
  }

  /* Floating UI on the stage (excluded from pan / click-to-close) */
  .stage-nav {
    position: absolute;
    top: 50%;
    transform: translateY(-50%);
    width: 44px;
    height: 64px;
    display: flex;
    align-items: center;
    justify-content: center;
    border-radius: 10px;
    border: 1px solid rgba(255, 255, 255, 0.1);
    background: rgba(0, 0, 0, 0.35);
    backdrop-filter: blur(6px);
    color: rgba(255, 255, 255, 0.8);
    cursor: pointer;
    opacity: 0.55;
    transition:
      opacity 0.15s,
      background 0.15s;
    z-index: 30;
  }
  .stage-nav:hover {
    opacity: 1;
    background: rgba(0, 0, 0, 0.6);
  }
  .stage-nav.prev {
    left: 0.75rem;
  }
  .stage-nav.next {
    right: 0.75rem;
  }
  .stage-badge {
    position: absolute;
    top: 0.75rem;
    left: 50%;
    transform: translateX(-50%);
    padding: 0.2rem 0.6rem;
    border-radius: 999px;
    background: color-mix(in srgb, var(--color-accent) 85%, transparent);
    color: #fff;
    font-size: 0.6875rem;
    font-family: var(--font-mono);
    z-index: 30;
    pointer-events: none;
  }
  .crop-bar {
    position: absolute;
    bottom: 1.25rem;
    left: 50%;
    transform: translateX(-50%);
    display: flex;
    align-items: center;
    gap: 0.5rem;
    background: color-mix(in srgb, var(--color-surface) 95%, transparent);
    border: 1px solid var(--color-border);
    border-radius: 9px;
    padding: 0.45rem 0.875rem;
    backdrop-filter: blur(8px);
    box-shadow: 0 8px 24px rgba(0, 0, 0, 0.4);
    z-index: 300;
    white-space: nowrap;
  }
  .crop-hint {
    font-size: 0.75rem;
    font-family: var(--font-mono);
    color: var(--color-text-muted);
  }
  .crop-btn {
    padding: 0.25rem 0.7rem;
    border-radius: 6px;
    font-size: 0.75rem;
    font-family: var(--font-mono);
    cursor: pointer;
    border: 1px solid;
    transition: all 0.15s;
  }
  .crop-btn.apply {
    background: var(--color-accent);
    border-color: var(--color-accent);
    color: #fff;
  }
  .crop-btn.apply:hover:not(:disabled) {
    background: var(--color-accent-dim);
    border-color: var(--color-accent-dim);
  }
  .crop-btn.apply:disabled {
    opacity: 0.4;
    cursor: not-allowed;
  }
  .crop-btn.cancel {
    background: var(--color-surface-2);
    border-color: var(--color-border);
    color: var(--color-text-muted);
  }
  .crop-btn.cancel:hover {
    color: var(--color-text);
    border-color: var(--color-border-hover);
  }
  .crop-active-bar {
    position: absolute;
    bottom: 1rem;
    left: 50%;
    transform: translateX(-50%);
    display: flex;
    align-items: center;
    gap: 0.625rem;
    background: color-mix(in srgb, var(--color-surface) 92%, transparent);
    border: 1px solid var(--color-border);
    border-radius: 8px;
    padding: 0.35rem 0.75rem;
    backdrop-filter: blur(8px);
    box-shadow: 0 4px 16px rgba(0, 0, 0, 0.4);
    z-index: 30;
  }
  .crop-active-label {
    display: flex;
    align-items: center;
    gap: 0.35rem;
    font-size: 0.6875rem;
    font-family: var(--font-mono);
    color: var(--color-accent);
  }
  .crop-reset-btn {
    background: none;
    border: 1px solid color-mix(in srgb, #ef4444 35%, transparent);
    border-radius: 5px;
    padding: 0.15rem 0.5rem;
    font-size: 0.6875rem;
    font-family: var(--font-mono);
    color: #f87171;
    cursor: pointer;
    transition: all 0.15s;
  }
  .crop-reset-btn:hover {
    background: color-mix(in srgb, #ef4444 12%, transparent);
    border-color: #ef4444;
  }
  .stage-chip {
    position: absolute;
    bottom: 0.875rem;
    font-size: 0.625rem;
    font-family: var(--font-mono);
    color: rgba(255, 255, 255, 0.45);
    background: rgba(0, 0, 0, 0.4);
    border: none;
    border-radius: 4px;
    padding: 0.15rem 0.4rem;
    z-index: 30;
  }
  .zoom-chip {
    left: 0.875rem;
    cursor: pointer;
  }
  .zoom-chip:hover {
    color: #fff;
  }
  .res-chip {
    right: 0.875rem;
    pointer-events: none;
  }

  /* ── Tool panel ──────────────────────────────────────────────────────────── */
  .tool-panel {
    width: 284px;
    flex-shrink: 0;
    background: var(--color-surface);
    border-left: 1px solid var(--color-border);
    display: flex;
    flex-direction: column;
    overflow: hidden;
  }
  .tp-header {
    padding: 0.75rem 1rem;
    border-bottom: 1px solid var(--color-border);
    background: var(--color-surface-2);
    flex-shrink: 0;
  }
  .tp-title {
    font-size: 0.8125rem;
    font-weight: 600;
    display: block;
    margin-bottom: 0.2rem;
  }
  .tp-keys {
    font-size: 0.625rem;
    font-family: var(--font-mono);
    color: var(--color-text-muted);
    line-height: 1.6;
  }
  .tp-keys kbd {
    background: var(--color-surface);
    border: 1px solid var(--color-border);
    border-radius: 3px;
    padding: 0 0.25em;
    margin-right: 0.15em;
  }
  .tp-body {
    flex: 1;
    overflow-y: auto;
    padding: 0.5rem 0;
    display: flex;
    flex-direction: column;
    gap: 0.125rem;
  }
  .tp-section {
    padding: 0.625rem 1rem;
  }
  .tp-section-label {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 0.5rem;
    font-size: 0.625rem;
    font-weight: 500;
    letter-spacing: 0.08em;
    text-transform: uppercase;
    color: var(--color-text-muted);
    margin-bottom: 0.5rem;
  }
  .tp-row {
    display: flex;
    gap: 0.3rem;
    flex-wrap: wrap;
  }
  .tp-chip {
    font-size: 0.625rem;
    font-family: var(--font-mono);
    color: var(--color-text-muted);
    margin-top: 0.35rem;
  }

  .tb {
    display: flex;
    align-items: center;
    gap: 0.3rem;
    padding: 0.3rem 0.6rem;
    border-radius: 6px;
    background: var(--color-surface-2);
    border: 1px solid var(--color-border);
    color: var(--color-text-dim);
    font-size: 0.75rem;
    font-family: var(--font-mono);
    cursor: pointer;
    transition: all 0.15s;
  }
  .tb:hover:not(:disabled) {
    background: var(--color-border);
    color: var(--color-text);
    border-color: var(--color-border-hover);
  }
  .tb:disabled {
    opacity: 0.4;
    cursor: not-allowed;
  }
  .tb-active {
    background: color-mix(
      in srgb,
      var(--color-accent) 15%,
      transparent
    ) !important;
    border-color: var(--color-accent) !important;
    color: var(--color-accent) !important;
  }
  .tb-wide {
    flex: 1;
    justify-content: center;
  }
  .tb-primary {
    background: var(--color-accent);
    border-color: var(--color-accent);
    color: #fff;
  }
  .tb-primary:hover:not(:disabled) {
    background: var(--color-accent-dim);
    border-color: var(--color-accent-dim);
    color: #fff;
  }
  .tb-danger {
    color: #f87171;
    border-color: color-mix(in srgb, #ef4444 35%, transparent);
  }
  .tb-danger:hover:not(:disabled) {
    background: color-mix(in srgb, #ef4444 12%, transparent) !important;
    border-color: #ef4444 !important;
  }

  .chip-row {
    display: flex;
    flex-wrap: wrap;
    gap: 0.25rem;
    margin-top: 0.5rem;
  }
  .chip {
    padding: 0.15rem 0.5rem;
    border-radius: 999px;
    border: 1px solid var(--color-border);
    background: transparent;
    color: var(--color-text-muted);
    font-size: 0.6875rem;
    font-family: var(--font-mono);
    cursor: pointer;
    transition: all 0.15s;
  }
  .chip:hover {
    color: var(--color-text);
    border-color: var(--color-border-hover);
  }
  .chip-active {
    color: var(--color-accent);
    border-color: var(--color-accent);
    background: color-mix(in srgb, var(--color-accent) 12%, transparent);
  }

  /* Presets */
  .preset-grid {
    display: grid;
    grid-template-columns: repeat(4, 1fr);
    gap: 0.4rem;
  }
  .preset {
    display: flex;
    flex-direction: column;
    gap: 0.2rem;
    padding: 0;
    background: none;
    border: none;
    cursor: pointer;
    color: var(--color-text-muted);
    min-width: 0;
  }
  .preset-thumb {
    position: relative;
    display: block;
    aspect-ratio: 4 / 3;
    border-radius: 6px;
    overflow: hidden;
    border: 1.5px solid var(--color-border);
    background: var(--color-surface-2);
    transition: border-color 0.15s;
  }
  .preset-thumb img {
    width: 100%;
    height: 100%;
    object-fit: cover;
    display: block;
  }
  .preset-thumb .ov {
    position: absolute;
    inset: 0;
    pointer-events: none;
  }
  .preset:hover .preset-thumb {
    border-color: var(--color-border-hover);
  }
  .preset.active .preset-thumb {
    border-color: var(--color-accent);
  }
  .preset.active .preset-name {
    color: var(--color-accent);
  }
  .preset-name {
    font-size: 0.5625rem;
    font-family: var(--font-mono);
    text-align: center;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }

  /* Sliders → flat "scrub" rows: drag anywhere on the row, the fill grows from the default value */
  .scrub {
    position: relative;
    height: 30px;
    margin-bottom: 3px;
    border-radius: 7px;
    background: color-mix(
      in srgb,
      var(--color-surface-2) 85%,
      var(--color-text) 3%
    );
    overflow: hidden;
    isolation: isolate;
    transition: background 0.15s;
  }
  .scrub:hover {
    background: color-mix(
      in srgb,
      var(--color-surface-2) 80%,
      var(--color-text) 8%
    );
  }
  .scrub::before {
    content: '';
    position: absolute;
    top: 0;
    bottom: 0;
    left: var(--lo);
    width: var(--w);
    background: linear-gradient(
      90deg,
      color-mix(in srgb, var(--color-accent) 22%, transparent),
      color-mix(in srgb, var(--color-accent) 40%, transparent)
    );
    z-index: 0;
    pointer-events: none;
  }
  .scrub.has-def::after {
    content: '';
    position: absolute;
    top: 9px;
    bottom: 9px;
    left: var(--def);
    width: 1px;
    background: var(--color-text-muted);
    opacity: 0.45;
    z-index: 0;
    pointer-events: none;
  }
  .scrub-label,
  .scrub-val {
    position: absolute;
    top: 50%;
    transform: translateY(-50%);
    font-size: 0.71875rem;
    line-height: 1;
    pointer-events: none;
    z-index: 1;
    white-space: nowrap;
  }
  .scrub-label {
    left: 0.7rem;
    font-weight: 500;
    letter-spacing: 0.01em;
    color: var(--color-text-dim);
    transition: color 0.15s;
  }
  .scrub-val {
    right: 0.7rem;
    font-family: var(--font-mono);
    font-size: 0.6875rem;
    color: var(--color-text-muted);
    transition: color 0.15s;
  }
  .scrub.changed .scrub-label {
    color: var(--color-text);
  }
  .scrub.changed .scrub-val {
    color: var(--color-accent);
  }
  .scrub-in {
    -webkit-appearance: none;
    appearance: none;
    position: absolute;
    inset: 0;
    width: 100%;
    height: 100%;
    margin: 0;
    padding: 0;
    background: transparent;
    cursor: ew-resize;
    z-index: 2;
    outline: none;
    touch-action: pan-y;
  }
  .scrub-in::-webkit-slider-runnable-track {
    height: 30px;
    background: transparent;
  }
  .scrub-in::-webkit-slider-thumb {
    -webkit-appearance: none;
    width: 2px;
    height: 30px;
    border-radius: 1px;
    background: var(--color-accent);
    opacity: 0;
    transition: opacity 0.15s;
  }
  .scrub:hover .scrub-in::-webkit-slider-thumb,
  .scrub-in:focus-visible::-webkit-slider-thumb,
  .scrub-in:active::-webkit-slider-thumb {
    opacity: 0.9;
  }
  .scrub-in::-moz-range-track {
    height: 30px;
    background: transparent;
  }
  .scrub-in::-moz-range-thumb {
    width: 2px;
    height: 30px;
    border: none;
    border-radius: 1px;
    background: var(--color-accent);
    opacity: 0;
  }
  .scrub:hover .scrub-in::-moz-range-thumb,
  .scrub-in:focus-visible::-moz-range-thumb {
    opacity: 0.9;
  }
  .scrub:has(.scrub-in:focus-visible) {
    box-shadow: inset 0 0 0 1.5px
      color-mix(in srgb, var(--color-accent) 60%, transparent);
  }
  .tf-quality {
    flex: 1;
    min-width: 0;
  }
  .tf-quality .scrub {
    margin-bottom: 0;
  }
  .toggle-row {
    display: flex;
    align-items: center;
    justify-content: space-between;
    height: 30px;
    padding: 0 0.7rem;
    border-radius: 7px;
    background: color-mix(
      in srgb,
      var(--color-surface-2) 85%,
      var(--color-text) 3%
    );
    font-size: 0.71875rem;
    font-weight: 500;
    color: var(--color-text-dim);
    cursor: pointer;
    transition: background 0.15s;
  }
  .toggle-row:hover {
    background: color-mix(
      in srgb,
      var(--color-surface-2) 80%,
      var(--color-text) 8%
    );
  }
  .toggle-row input {
    accent-color: var(--color-accent);
    width: 15px;
    height: 15px;
    cursor: pointer;
  }

  /* Footer */
  .tp-footer {
    padding: 0.6rem 1rem;
    border-top: 1px solid var(--color-border);
    display: flex;
    flex-direction: column;
    align-items: stretch;
    gap: 0.5rem;
    flex-shrink: 0;
    background: var(--color-surface-2);
  }
  .tf-btn {
    padding: 0.35rem 0.7rem;
    border-radius: 6px;
    font-size: 0.75rem;
    font-family: var(--font-mono);
    cursor: pointer;
    border: 1px solid var(--color-border);
    background: transparent;
    color: var(--color-text-muted);
    transition: all 0.15s;
  }
  .tf-btn:hover:not(:disabled) {
    color: #f87171;
    border-color: #ef4444;
    background: color-mix(in srgb, #ef4444 8%, transparent);
  }
  .tf-btn:disabled {
    opacity: 0.4;
    cursor: not-allowed;
  }
  .fmt {
    margin-left: auto;
    display: flex;
    align-items: center;
    gap: 0.4rem;
    font-size: 0.6875rem;
    font-family: var(--font-mono);
    color: var(--color-text-muted);
  }
  .fmt select {
    background: var(--color-surface);
    color: var(--color-text-dim);
    border: 1px solid var(--color-border);
    border-radius: 6px;
    padding: 0.25rem 0.4rem;
    font-size: 0.75rem;
    font-family: var(--font-mono);
    cursor: pointer;
  }

  /* ── Sidebar tabs ────────────────────────────────────────────────────────── */
  .tp-tabs {
    display: flex;
    flex-shrink: 0;
    gap: 2px;
    margin: 0.6rem 1rem 0.1rem;
    padding: 3px;
    border-radius: 9px;
    background: var(--color-surface-2);
  }
  .tp-tab {
    flex: 1;
    padding: 0.4rem 0.25rem;
    background: none;
    border: none;
    border-radius: 6px;
    color: var(--color-text-muted);
    font-size: 0.71875rem;
    font-weight: 500;
    cursor: pointer;
    transition:
      color 0.15s,
      background 0.15s,
      box-shadow 0.15s;
  }
  .tp-tab:hover {
    color: var(--color-text);
  }
  .tp-tab.active {
    color: var(--color-text);
    background: var(--color-surface);
    box-shadow:
      0 1px 3px rgba(0, 0, 0, 0.35),
      inset 0 0 0 1px color-mix(in srgb, var(--color-accent) 35%, transparent);
  }
  .tp-link {
    display: inline-flex;
    align-items: center;
    gap: 0.25rem;
    padding: 0.1rem 0.4rem;
    border-radius: 5px;
    border: 1px solid var(--color-border);
    background: transparent;
    color: var(--color-text-dim);
    font-size: 0.625rem;
    font-family: var(--font-mono);
    letter-spacing: 0;
    text-transform: none;
    cursor: pointer;
    transition: all 0.15s;
  }
  .tp-link:hover:not(:disabled) {
    color: var(--color-accent);
    border-color: var(--color-accent);
  }
  .tp-link:disabled {
    opacity: 0.4;
    cursor: not-allowed;
  }
  .chip-label {
    font-size: 0.6875rem;
    font-family: var(--font-mono);
    color: var(--color-text-muted);
    align-self: center;
    margin-right: 0.15rem;
  }

  /* ── Histogram + curves ──────────────────────────────────────────────────── */
  .hist {
    display: block;
    width: 100%;
    height: 72px;
    border-radius: 8px;
    background: #0d0e13;
    border: 1px solid var(--color-border);
  }
  .hist-in {
    fill: rgba(255, 255, 255, 0.16);
  }
  .hist-r,
  .hist-g,
  .hist-b {
    mix-blend-mode: screen;
  }
  .hist-r {
    fill: rgba(255, 60, 60, 0.7);
  }
  .hist-g {
    fill: rgba(60, 220, 90, 0.7);
  }
  .hist-b {
    fill: rgba(70, 120, 255, 0.7);
  }
  .curve {
    display: block;
    width: 100%;
    aspect-ratio: 1;
    margin-top: 0.5rem;
    border-radius: 8px;
    background: #0d0e13;
    border: 1px solid var(--color-border);
    touch-action: none;
    cursor: crosshair;
  }
  .curve-bg {
    fill: rgba(255, 255, 255, 0.02);
    stroke: var(--color-border-hover);
    stroke-width: 1;
  }
  .curve-grid {
    stroke: rgba(255, 255, 255, 0.08);
    stroke-width: 1;
  }
  .curve-diag {
    stroke: rgba(255, 255, 255, 0.18);
    stroke-width: 1;
    stroke-dasharray: 4 4;
  }
  .curve-pt {
    fill: #0d0e13;
    stroke-width: 2.2;
    cursor: grab;
  }
  .curve-chan.chip-active {
    color: var(--c);
    border-color: var(--c);
    background: color-mix(in srgb, var(--c) 14%, transparent);
  }

  /* ── Markup ──────────────────────────────────────────────────────────────── */
  .markup-layer {
    position: absolute;
    display: block;
    max-width: none;
    max-height: none;
    pointer-events: none;
    user-select: none;
    transform-origin: center center;
    overflow: hidden;
  }
  .markup-layer.xform-anim {
    transition: transform 0.25s ease;
  }
  .fx-defs {
    position: absolute;
    width: 0;
    height: 0;
    overflow: hidden;
    pointer-events: none;
  }
  .canvas-stage.marking {
    cursor: crosshair;
  }
  .canvas-stage.marking[data-tool='select'] {
    cursor: default;
  }
  .canvas-stage.marking[data-tool='text'] {
    cursor: text;
  }
  .canvas-stage.marking[data-tool='brush'],
  .canvas-stage.marking[data-tool='blur'],
  .canvas-stage.marking[data-tool='pixel'] {
    cursor: none;
  }
  .tool-grid {
    display: grid;
    grid-template-columns: repeat(3, 1fr);
    gap: 3px;
  }
  .tool-btn {
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: 0.3rem;
    padding: 0.6rem 0.1rem 0.5rem;
    border-radius: 8px;
    background: color-mix(
      in srgb,
      var(--color-surface-2) 85%,
      var(--color-text) 3%
    );
    border: 1px solid transparent;
    color: var(--color-text-dim);
    font-size: 0.625rem;
    font-weight: 500;
    cursor: pointer;
    transition:
      background 0.15s,
      color 0.15s,
      border-color 0.15s;
  }
  .tool-btn:hover {
    background: color-mix(
      in srgb,
      var(--color-surface-2) 80%,
      var(--color-text) 8%
    );
    color: var(--color-text);
  }
  .swatches {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.35rem;
    margin-bottom: 0.5rem;
  }
  .swatch {
    width: 20px;
    height: 20px;
    padding: 0;
    border-radius: 50%;
    border: 2px solid var(--color-border-hover);
    cursor: pointer;
    transition: transform 0.1s;
  }
  .swatch:hover {
    transform: scale(1.12);
  }
  .swatch.sel {
    border-color: var(--color-accent);
    box-shadow: 0 0 0 2px
      color-mix(in srgb, var(--color-accent) 35%, transparent);
  }
  .swatch-input {
    width: 24px;
    height: 24px;
    padding: 0;
    border: none;
    background: none;
    cursor: pointer;
  }
  .mark-text {
    width: 100%;
    box-sizing: border-box;
    resize: vertical;
    background: var(--color-surface-2);
    border: 1px solid var(--color-border);
    border-radius: 8px;
    padding: 0.45rem 0.6rem;
    color: var(--color-text);
    font-family: var(--font-mono);
    font-size: 0.75rem;
    outline: none;
  }
  .mark-text:focus {
    border-color: var(--color-accent);
  }
  .layer-list {
    display: flex;
    flex-direction: column;
    gap: 0.25rem;
    max-height: 180px;
    overflow-y: auto;
  }
  .layer {
    display: flex;
    align-items: center;
    gap: 0.25rem;
    border-radius: 7px;
    border: 1px solid var(--color-border);
    background: var(--color-surface-2);
  }
  .layer.sel {
    border-color: var(--color-accent);
    background: color-mix(
      in srgb,
      var(--color-accent) 10%,
      var(--color-surface-2)
    );
  }
  .layer-main {
    flex: 1;
    min-width: 0;
    display: flex;
    align-items: center;
    gap: 0.5rem;
    padding: 0.3rem 0.5rem;
    background: none;
    border: none;
    color: var(--color-text-dim);
    font-size: 0.6875rem;
    font-family: var(--font-mono);
    text-align: left;
    cursor: pointer;
  }
  .layer-dot {
    width: 10px;
    height: 10px;
    border-radius: 50%;
    flex-shrink: 0;
    border: 1px solid rgba(255, 255, 255, 0.35);
  }
  .layer-name {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  /* ── Footer rows ─────────────────────────────────────────────────────────── */
  .tf-row {
    display: flex;
    align-items: center;
    gap: 0.5rem;
    width: 100%;
  }
  .fmt-left {
    margin-left: 0;
  }
  .tf-copy {
    margin-left: auto;
    display: inline-flex;
    align-items: center;
    gap: 0.3rem;
  }
  .tf-copy:hover:not(:disabled) {
    color: var(--color-accent);
    border-color: var(--color-accent);
    background: color-mix(in srgb, var(--color-accent) 8%, transparent);
  }

  /* ── Upload ──────────────────────────────────────────────────────────────── */
  .upload-bd {
    z-index: 300;
  }
  .dialog.upload-dialog {
    width: min(640px, calc(100vw - 2rem));
    max-height: calc(100vh - 3rem);
    align-items: stretch;
    text-align: left;
    padding: 1.5rem;
  }
  .upload-dialog .up-head .dlg-title {
    text-align: left;
  }
  .up-sub {
    margin: 0.35rem 0 0;
    font-size: 0.75rem;
    line-height: 1.5;
    color: var(--color-text-muted);
  }
  .up-sub code {
    font-family: var(--font-mono);
    font-size: 0.6875rem;
    background: var(--color-surface-2);
    border: 1px solid var(--color-border);
    border-radius: 4px;
    padding: 0.05em 0.35em;
  }
  .up-list {
    flex: 1;
    min-height: 0;
    overflow-y: auto;
    display: flex;
    flex-direction: column;
    gap: 0.5rem;
    margin: 0.75rem 0 0.25rem;
    padding-right: 0.15rem;
  }
  .up-row {
    display: flex;
    align-items: center;
    gap: 0.75rem;
    padding: 0.5rem;
    border-radius: 10px;
    background: var(--color-surface-2);
    border: 1px solid var(--color-border);
  }
  .up-row.bad {
    border-color: color-mix(in srgb, #ef4444 55%, transparent);
  }
  .up-row.ok {
    border-color: color-mix(in srgb, var(--color-success) 45%, transparent);
  }
  .up-thumb {
    width: 72px;
    height: 54px;
    object-fit: cover;
    border-radius: 6px;
    flex-shrink: 0;
    background: #000;
  }
  .up-main {
    flex: 1;
    min-width: 0;
    display: flex;
    flex-direction: column;
    gap: 0.25rem;
  }
  .up-name {
    display: flex;
    align-items: center;
    gap: 0.25rem;
  }
  .up-input {
    flex: 1;
    min-width: 0;
    background: var(--color-surface);
    border: 1px solid var(--color-border);
    border-radius: 6px;
    padding: 0.3rem 0.5rem;
    color: var(--color-text);
    font-family: var(--font-mono);
    font-size: 0.75rem;
    outline: none;
  }
  .up-input:focus {
    border-color: var(--color-accent);
  }
  .up-input:disabled {
    opacity: 0.6;
  }
  .up-ext {
    font-family: var(--font-mono);
    font-size: 0.75rem;
    color: var(--color-text-muted);
  }
  .up-icon {
    width: 26px;
    height: 26px;
    flex-shrink: 0;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    border-radius: 6px;
    border: 1px solid transparent;
    background: none;
    color: var(--color-text-muted);
    cursor: pointer;
    font-size: 0.8125rem;
  }
  .up-icon:hover:not(:disabled) {
    color: var(--color-text);
    border-color: var(--color-border-hover);
  }
  .up-icon:disabled {
    opacity: 0.35;
    cursor: not-allowed;
  }
  .up-meta {
    font-size: 0.6875rem;
    font-family: var(--font-mono);
    color: var(--color-text-muted);
  }
  .up-bad {
    color: #f87171;
  }
  .up-ok {
    color: var(--color-success);
  }
  .up-bar {
    height: 4px;
    border-radius: 2px;
    background: var(--color-border);
    overflow: hidden;
  }
  .up-bar-fill {
    height: 100%;
    background: var(--color-accent);
    transition: width 0.1s linear;
  }
  .up-actions {
    justify-content: flex-end;
  }
  .up-actions .dlg-btn {
    flex: 0 0 auto;
  }
  .dlg-primary {
    background: var(--color-accent);
    border-color: var(--color-accent);
    color: #fff;
  }
  .dlg-primary:hover:not(:disabled) {
    background: var(--color-accent-dim);
    border-color: var(--color-accent-dim);
  }

  .drop-overlay {
    position: fixed;
    inset: 0;
    z-index: 400;
    display: flex;
    align-items: center;
    justify-content: center;
    background: color-mix(in srgb, var(--color-bg) 78%, transparent);
    backdrop-filter: blur(4px);
    pointer-events: none;
    animation: fadein 0.1s ease;
  }
  .drop-card {
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: 0.5rem;
    padding: 2.5rem 3.5rem;
    border: 2px dashed var(--color-accent);
    border-radius: 16px;
    background: var(--color-surface);
    color: var(--color-accent);
  }
  .drop-card strong {
    font-size: 1rem;
    color: var(--color-text);
  }
  .drop-card span {
    font-size: 0.75rem;
    font-family: var(--font-mono);
    color: var(--color-text-muted);
  }

  .toast {
    position: fixed;
    left: 50%;
    bottom: 1.5rem;
    transform: translateX(-50%);
    z-index: 500;
    max-width: min(560px, calc(100vw - 2rem));
    padding: 0.55rem 1rem;
    border-radius: 9px;
    background: var(--color-surface-2);
    border: 1px solid var(--color-border-hover);
    box-shadow: 0 10px 30px rgba(0, 0, 0, 0.45);
    color: var(--color-text);
    font-size: 0.75rem;
    font-family: var(--font-mono);
    animation: fadeUp 0.2s ease both;
  }

  /* ── Delete dialog ────────────────────────────────────────────────────────── */
  .dialog-bd {
    position: fixed;
    inset: 0;
    z-index: 200;
    background: rgba(0, 0, 0, 0.72);
    backdrop-filter: blur(6px);
    display: flex;
    align-items: center;
    justify-content: center;
    animation: fadein 0.15s ease;
  }
  .dialog {
    background: var(--color-surface);
    border: 1px solid var(--color-border);
    border-radius: 14px;
    padding: 2rem;
    width: min(420px, calc(100vw - 2rem));
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: 0.625rem;
    text-align: center;
    box-shadow: 0 24px 60px rgba(0, 0, 0, 0.5);
  }
  .dlg-icon {
    width: 46px;
    height: 46px;
    border-radius: 12px;
    background: color-mix(in srgb, #ef4444 10%, transparent);
    border: 1px solid color-mix(in srgb, #ef4444 28%, transparent);
    display: flex;
    align-items: center;
    justify-content: center;
    color: #f87171;
    margin-bottom: 0.25rem;
  }
  .dlg-title {
    font-size: 1rem;
    font-weight: 600;
    margin: 0;
  }
  .dlg-sub {
    font-size: 0.75rem;
    font-family: var(--font-mono);
    color: var(--color-text-muted);
    margin: 0;
    word-break: break-all;
  }
  .dlg-err {
    font-size: 0.75rem;
    color: #f87171;
    margin: 0;
  }
  .dlg-actions {
    display: flex;
    gap: 0.5rem;
    margin-top: 0.625rem;
    width: 100%;
  }
  .dlg-btn {
    flex: 1;
    padding: 0.5rem 1rem;
    border-radius: 8px;
    font-size: 0.8125rem;
    font-weight: 500;
    cursor: pointer;
    border: 1px solid var(--color-border);
    transition: all 0.15s;
  }
  .dlg-btn:disabled {
    opacity: 0.5;
    cursor: not-allowed;
  }
  .dlg-cancel {
    background: var(--color-surface-2);
    color: var(--color-text-dim);
  }
  .dlg-cancel:hover:not(:disabled) {
    border-color: var(--color-border-hover);
    color: var(--color-text);
  }
  .dlg-confirm {
    background: #ef4444;
    border-color: #ef4444;
    color: #fff;
  }
  .dlg-confirm:hover:not(:disabled) {
    background: #dc2626;
    border-color: #dc2626;
  }

  /* ── Responsive ──────────────────────────────────────────────────────────── */
  /* Touch screens have no hover: the invisible overlay buttons would swallow taps meant to open the editor. */
  @media (hover: none) {
    .gallery-overlay {
      display: none;
    }
    .tp-keys {
      display: none;
    }
  }
  @media (max-width: 900px) {
    .btn-label {
      display: none;
    }
  }
  @media (max-width: 768px) {
    .main {
      padding: 1.5rem 1rem 3rem;
      gap: 1.5rem;
    }
    .header-inner {
      padding: 0 1rem;
    }
    .gallery-grid {
      grid-template-columns: repeat(2, 1fr);
    }
    .editor-backdrop {
      flex-direction: column;
    }
    .tool-panel {
      width: 100%;
      height: 260px;
      border-left: none;
      border-top: 1px solid var(--color-border);
    }
    .tp-body {
      flex-direction: row;
      overflow-x: auto;
      padding: 0.5rem;
    }
    .tp-section {
      min-width: 220px;
    }
    .editor-topbar {
      gap: 0.4rem;
    }
    .ed-title-block {
      display: none;
    }
    .ed-nav {
      margin-right: auto;
    }
    .ed-top-right {
      gap: 0.25rem;
    }
    .ed-top-btn {
      padding: 0.3rem 0.45rem;
    }
    .ed-counter {
      min-width: 3.25rem;
    }
    .stage-nav {
      width: 36px;
      height: 52px;
    }
    .crop-bar {
      flex-wrap: wrap;
      justify-content: center;
      max-width: calc(100% - 1rem);
    }
    .crop-hint {
      display: none;
    }
  }
</style>
