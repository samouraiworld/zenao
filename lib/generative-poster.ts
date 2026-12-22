export interface KoderaPosterPalette {
  id: "vermilion" | "cobalt" | "amber";
  accent: string;
  secondaryAccent: string;
  surfaceLight: string;
  surfaceDark: string;
  inkLight: string;
  inkDark: string;
}

const KODERA_PALETTES: readonly KoderaPosterPalette[] = [
  {
    id: "vermilion",
    accent: "#E8451C",
    secondaryAccent: "#D97706",
    surfaceLight: "#EFEFE9",
    surfaceDark: "#15171A",
    inkLight: "#11161B",
    inkDark: "#F5F6F7",
  },
  {
    id: "cobalt",
    accent: "#2B4BDB",
    secondaryAccent: "#E8451C",
    surfaceLight: "#EFEFE9",
    surfaceDark: "#15171A",
    inkLight: "#11161B",
    inkDark: "#F5F6F7",
  },
  {
    id: "amber",
    accent: "#D97706",
    secondaryAccent: "#2B4BDB",
    surfaceLight: "#EFEFE9",
    surfaceDark: "#15171A",
    inkLight: "#11161B",
    inkDark: "#F5F6F7",
  },
];

export function hashPosterSeed(seed: string): number {
  let hash = 2166136261;
  const input = seed || "zenao";
  for (let i = 0; i < input.length; i++) {
    hash ^= input.charCodeAt(i);
    hash = Math.imul(hash, 16777619);
  }
  return hash >>> 0;
}

export interface PosterSpec {
  palette: KoderaPosterPalette;
  variant: 0 | 1 | 2;
  code: string;
}

export function getPosterSpec(seed: string): PosterSpec {
  const hash = hashPosterSeed(seed);
  const palette = KODERA_PALETTES[hash % KODERA_PALETTES.length];
  const variant = ((hash >>> 4) % 3) as 0 | 1 | 2;
  const code = `Z-${String(hash % 1000).padStart(3, "0")}`;
  return { palette, variant, code };
}

export function generativeAvatarDataUri(seed: string): string {
  const { palette, variant } = getPosterSpec(seed);
  const shapes = [
    `<circle cx="32" cy="32" r="14" fill="none" stroke="${palette.accent}" stroke-width="3"/><circle cx="32" cy="32" r="5" fill="${palette.secondaryAccent}"/>`,
    `<rect x="17" y="17" width="30" height="30" fill="none" stroke="${palette.accent}" stroke-width="3"/><line x1="17" y1="47" x2="47" y2="17" stroke="${palette.secondaryAccent}" stroke-width="2.5"/>`,
    `<polygon points="32,14 48,46 16,46" fill="none" stroke="${palette.accent}" stroke-width="3"/><circle cx="32" cy="36" r="4" fill="${palette.secondaryAccent}"/>`,
  ];
  const svg = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64"><rect width="64" height="64" fill="#15171A"/><g opacity="0.22" stroke="#F5F6F7" stroke-width="0.75"><line x1="0" y1="32" x2="64" y2="32"/><line x1="32" y1="0" x2="32" y2="64"/></g>${shapes[variant]}</svg>`;
  return `data:image/svg+xml;utf8,${encodeURIComponent(svg)}`;
}
