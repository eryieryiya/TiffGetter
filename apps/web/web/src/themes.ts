import type { ThemeMode, ThemePairKey } from './types'

export interface ThemeColors {
  bg: string
  panel: string
  panelAlt: string
  border: string
  text: string
  muted: string
  accent: string
  success: string
  warning: string
  danger: string
  info: string
  logBg: string
  logText: string
  stripe: string
}

export interface ThemePair {
  label: string
  dark: ThemeColors
  light: ThemeColors
}

export const THEME_PAIRS: Record<ThemePairKey, ThemePair> = {
  'tokyo-night': {
    label: 'Tokyo Night',
    dark: {
      bg: '#1a1b26',
      panel: '#24283b',
      panelAlt: '#1f2335',
      border: '#3b4261',
      text: '#c0caf5',
      muted: '#7f8ab5',
      accent: '#7aa2f7',
      success: '#9ece6a',
      warning: '#e0af68',
      danger: '#f7768e',
      info: '#7dcfff',
      logBg: '#16161e',
      logText: '#a9b1d6',
      stripe: '#2a2f45',
    },
    light: {
      bg: '#eef1f8',
      panel: '#f7f9ff',
      panelAlt: '#e6ebf7',
      border: '#c3cbe0',
      text: '#343b58',
      muted: '#6f7896',
      accent: '#2e7de9',
      success: '#587539',
      warning: '#8c6c3e',
      danger: '#c64343',
      info: '#007197',
      logBg: '#f5f7ff',
      logText: '#343b58',
      stripe: '#e8ecf4',
    },
  },
  everforest: {
    label: 'Everforest',
    dark: {
      bg: '#232a2e',
      panel: '#2d353b',
      panelAlt: '#343f44',
      border: '#475258',
      text: '#d3c6aa',
      muted: '#9da9a0',
      accent: '#a7c080',
      success: '#a7c080',
      warning: '#dbbc7f',
      danger: '#e67e80',
      info: '#7fbbb3',
      logBg: '#1e2529',
      logText: '#d3c6aa',
      stripe: '#354046',
    },
    light: {
      bg: '#f3efda',
      panel: '#fdf6e3',
      panelAlt: '#edeada',
      border: '#d8d3ba',
      text: '#5c6a72',
      muted: '#829181',
      accent: '#8da101',
      success: '#8da101',
      warning: '#dfa000',
      danger: '#f85552',
      info: '#3a94c5',
      logBg: '#f7f2e3',
      logText: '#5c6a72',
      stripe: '#eee8d5',
    },
  },
  dracula: {
    label: 'Dracula',
    dark: {
      bg: '#21222c',
      panel: '#282a36',
      panelAlt: '#343746',
      border: '#44475a',
      text: '#f8f8f2',
      muted: '#a6a8c0',
      accent: '#bd93f9',
      success: '#50fa7b',
      warning: '#f1fa8c',
      danger: '#ff5555',
      info: '#8be9fd',
      logBg: '#191a21',
      logText: '#f8f8f2',
      stripe: '#323544',
    },
    light: {
      bg: '#f1f1f8',
      panel: '#fbfbfe',
      panelAlt: '#e9e9f2',
      border: '#c9c9dd',
      text: '#282a36',
      muted: '#5c5f77',
      accent: '#7c4dff',
      success: '#2e7d32',
      warning: '#b28704',
      danger: '#d32f2f',
      info: '#0277bd',
      logBg: '#f8f8ff',
      logText: '#282a36',
      stripe: '#ececf6',
    },
  },
  catppuccin: {
    label: 'Catppuccin',
    dark: {
      bg: '#181825',
      panel: '#1e1e2e',
      panelAlt: '#313244',
      border: '#45475a',
      text: '#cdd6f4',
      muted: '#a6adc8',
      accent: '#cba6f7',
      success: '#a6e3a1',
      warning: '#f9e2af',
      danger: '#f38ba8',
      info: '#89dceb',
      logBg: '#11111b',
      logText: '#cdd6f4',
      stripe: '#2a2b3d',
    },
    light: {
      bg: '#e9edf3',
      panel: '#eff1f5',
      panelAlt: '#e2e5ec',
      border: '#bcc0cc',
      text: '#4c4f69',
      muted: '#6c6f85',
      accent: '#8839ef',
      success: '#40a02b',
      warning: '#df8e1d',
      danger: '#d20f39',
      info: '#04a5e5',
      logBg: '#f7f8fb',
      logText: '#4c4f69',
      stripe: '#e6e9ef',
    },
  },
  nord: {
    label: 'Nord',
    dark: {
      bg: '#272c36',
      panel: '#2e3440',
      panelAlt: '#3b4252',
      border: '#4c566a',
      text: '#eceff4',
      muted: '#a9b3c4',
      accent: '#88c0d0',
      success: '#a3be8c',
      warning: '#ebcb8b',
      danger: '#bf616a',
      info: '#81a1c1',
      logBg: '#222831',
      logText: '#e5e9f0',
      stripe: '#39404f',
    },
    light: {
      bg: '#e7ecf3',
      panel: '#eceff4',
      panelAlt: '#e5e9f0',
      border: '#c2cad6',
      text: '#2e3440',
      muted: '#5e6a7c',
      accent: '#5e81ac',
      success: '#4c7a34',
      warning: '#b48a1f',
      danger: '#bf616a',
      info: '#5e81ac',
      logBg: '#f4f6fa',
      logText: '#2e3440',
      stripe: '#dfe4ec',
    },
  },
  gruvbox: {
    label: 'Gruvbox',
    dark: {
      bg: '#1d2021',
      panel: '#282828',
      panelAlt: '#3c3836',
      border: '#504945',
      text: '#ebdbb2',
      muted: '#bdae93',
      accent: '#fabd2f',
      success: '#b8bb26',
      warning: '#fabd2f',
      danger: '#fb4934',
      info: '#83a598',
      logBg: '#141617',
      logText: '#ebdbb2',
      stripe: '#33302c',
    },
    light: {
      bg: '#f3ecd0',
      panel: '#fbf1c7',
      panelAlt: '#f2e5bc',
      border: '#d5c4a1',
      text: '#3c3836',
      muted: '#7c6f64',
      accent: '#b57614',
      success: '#79740e',
      warning: '#b57614',
      danger: '#cc241d',
      info: '#076678',
      logBg: '#f7f0d8',
      logText: '#3c3836',
      stripe: '#efe3bd',
    },
  },
  vapor: {
    label: 'Vapor',
    dark: {
      bg: '#150c24',
      panel: '#1a1030',
      panelAlt: '#2a1b4a',
      border: '#4a2d75',
      text: '#f0e6ff',
      muted: '#b39ddb',
      accent: '#ff71ce',
      success: '#72f1b8',
      warning: '#fede5d',
      danger: '#ff3864',
      info: '#36f9f6',
      logBg: '#10081c',
      logText: '#f0e6ff',
      stripe: '#291745',
    },
    light: {
      bg: '#f6e9ff',
      panel: '#fdf3ff',
      panelAlt: '#f3e5ff',
      border: '#d8b4fe',
      text: '#3b1f5c',
      muted: '#7e5a9e',
      accent: '#c026d3',
      success: '#15803d',
      warning: '#b45309',
      danger: '#dc2626',
      info: '#2563eb',
      logBg: '#fbf0ff',
      logText: '#3b1f5c',
      stripe: '#f1ddff',
    },
  },
  minty: {
    label: 'Minty',
    dark: {
      bg: '#0b1816',
      panel: '#0f1f1c',
      panelAlt: '#16332e',
      border: '#245248',
      text: '#d7f5ec',
      muted: '#8ec5b8',
      accent: '#4fd1c5',
      success: '#68d391',
      warning: '#f6e05e',
      danger: '#fc8181',
      info: '#63b3ed',
      logBg: '#081311',
      logText: '#d7f5ec',
      stripe: '#14302b',
    },
    light: {
      bg: '#e7f6f1',
      panel: '#f2fbf8',
      panelAlt: '#e6f6f1',
      border: '#b7dfd4',
      text: '#1a3b35',
      muted: '#4f756d',
      accent: '#0f9d8a',
      success: '#2f855a',
      warning: '#b7791f',
      danger: '#c53030',
      info: '#2b6cb0',
      logBg: '#f7fdfb',
      logText: '#1a3b35',
      stripe: '#e3f4ee',
    },
  },
}

export const THEME_KEYS = Object.keys(THEME_PAIRS) as ThemePairKey[]

export function applyTheme(pair: ThemePairKey, mode: ThemeMode): void {
  const colors = THEME_PAIRS[pair][mode]
  const root = document.documentElement
  root.style.setProperty('--bg', colors.bg)
  root.style.setProperty('--panel', colors.panel)
  root.style.setProperty('--panel-alt', colors.panelAlt)
  root.style.setProperty('--border', colors.border)
  root.style.setProperty('--text', colors.text)
  root.style.setProperty('--muted', colors.muted)
  root.style.setProperty('--accent', colors.accent)
  root.style.setProperty('--success', colors.success)
  root.style.setProperty('--warning', colors.warning)
  root.style.setProperty('--danger', colors.danger)
  root.style.setProperty('--info', colors.info)
  root.style.setProperty('--log-bg', colors.logBg)
  root.style.setProperty('--log-text', colors.logText)
  root.style.setProperty('--stripe', colors.stripe)
  root.dataset.mode = mode
  root.style.colorScheme = mode
}
