import { Locale } from '../i18n/translations';

const zhNames =
  typeof Intl !== 'undefined' && Intl.DisplayNames
    ? new Intl.DisplayNames(['zh-CN'], { type: 'region' })
    : null;

const enNames =
  typeof Intl !== 'undefined' && Intl.DisplayNames
    ? new Intl.DisplayNames(['en-US'], { type: 'region' })
    : null;

const customNames: Record<string, { zh: string; en: string }> = {
  CN: { zh: '中国', en: 'China' },
  HK: { zh: '中国香港', en: 'Hong Kong' },
  TW: { zh: '中国台湾', en: 'Taiwan' },
  MO: { zh: '中国澳门', en: 'Macau' },
  US: { zh: '美国', en: 'United States' },
  JP: { zh: '日本', en: 'Japan' },
  SG: { zh: '新加坡', en: 'Singapore' },
  KR: { zh: '韩国', en: 'South Korea' },
  GB: { zh: '英国', en: 'United Kingdom' },
  UK: { zh: '英国', en: 'United Kingdom' },
  DE: { zh: '德国', en: 'Germany' },
  FR: { zh: '法国', en: 'France' },
  NL: { zh: '荷兰', en: 'Netherlands' },
  CA: { zh: '加拿大', en: 'Canada' },
  AU: { zh: '澳大利亚', en: 'Australia' },
  OTHER: { zh: '其他地区', en: 'Other' },
};

export const COMMON_REGION_CODES = [
  'CN', 'HK', 'TW', 'MO', 'JP', 'SG', 'KR', 'US', 'GB', 'DE', 'FR', 'NL', 'CA', 'AU',
  'IN', 'MY', 'TH', 'VN', 'PH', 'ID', 'TR', 'RU', 'BR', 'AR', 'IT', 'ES', 'CH',
  'SE', 'NO', 'FI', 'PL', 'IE', 'AE', 'ZA', 'UA', 'MX', 'IL', 'NZ', 'AT', 'BE',
  'CZ', 'DK', 'PT', 'GR', 'HU', 'RO', 'LU', 'OTHER',
];

export function regionCodeToFlag(code: string): string {
  const c = (code || '').trim().toUpperCase();
  if (!c || c === 'OTHER') return '🌐';
  const norm = c === 'UK' ? 'GB' : c;
  if (!/^[A-Z]{2}$/.test(norm)) return '🌐';
  const cp1 = 0x1f1e6 + (norm.charCodeAt(0) - 65);
  const cp2 = 0x1f1e6 + (norm.charCodeAt(1) - 65);
  return String.fromCodePoint(cp1, cp2);
}

export function getRegionName(code: string, locale: Locale): string {
  const c = (code || '').trim().toUpperCase();
  if (!c || c === 'OTHER') {
    return locale === 'zh-CN' ? customNames.OTHER.zh : customNames.OTHER.en;
  }
  const norm = c === 'UK' ? 'GB' : c;
  if (customNames[norm]) {
    return locale === 'zh-CN' ? customNames[norm].zh : customNames[norm].en;
  }
  try {
    const resolver = locale === 'zh-CN' ? zhNames : enNames;
    const resolved = resolver?.of(norm);
    if (resolved && resolved !== norm) return resolved;
  } catch {
    // ignore unsupported code
  }
  return norm;
}

export function formatRegionLabel(code: string, locale: Locale): string {
  const c = (code || '').trim().toUpperCase();
  if (!c) return '';
  const flag = regionCodeToFlag(c);
  const name = getRegionName(c, locale);
  if (c === 'OTHER') return `${flag} ${name}`;
  return `${flag} ${name} (${c})`;
}

export function buildRegionOptions(codes: string[], locale: Locale) {
  const unique = Array.from(new Set(codes.map((c) => c.trim().toUpperCase()).filter(Boolean))).sort();
  return unique.map((code) => ({
    value: code,
    label: formatRegionLabel(code, locale),
  }));
}
