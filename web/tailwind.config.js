/** @type {import('tailwindcss').Config} */
export default {
  content: ['./index.html', './src/**/*.{vue,js}'],
  theme: {
    extend: {
      colors: {
        ink: {
          950: '#07080b',
          900: '#0b0d12',
          850: '#0f1218',
          800: '#141821',
          750: '#1a1f2b',
          700: '#222837',
          600: '#2e3648',
          500: '#475269',
          400: '#6d7890',
        },
        cream: '#f3f0e8',
        amber: {
          DEFAULT: '#ffb454',
          300: '#ffd08f',
          400: '#ffc06e',
          500: '#ffb454',
          600: '#f09a36',
        },
        mint: {
          DEFAULT: '#5fe3c4',
          300: '#9af2df',
          400: '#7cead1',
          500: '#5fe3c4',
          600: '#2cc7a4',
        },
      },
      fontFamily: {
        sans: ['"Inter Variable"', '"Inter"', '"HarmonyOS Sans SC"', '"PingFang SC"', '"Microsoft YaHei"', 'system-ui', 'sans-serif'],
        mono: ['"JetBrains Mono Variable"', '"JetBrains Mono"', '"SFMono-Regular"', 'Consolas', 'monospace'],
      },
      boxShadow: {
        panel: '0 28px 60px -32px rgba(0,0,0,.85)',
        amber: '0 10px 30px -12px rgba(255,180,84,.55)',
        mint: '0 10px 30px -12px rgba(95,227,196,.45)',
      },
      keyframes: {
        shimmer: {
          '0%': { transform: 'translateX(-100%)' },
          '100%': { transform: 'translateX(300%)' },
        },
        pulseSoft: {
          '0%, 100%': { opacity: '1' },
          '50%': { opacity: '.35' },
        },
        floatIn: {
          '0%': { opacity: '0', transform: 'translateY(8px) scale(.98)' },
          '100%': { opacity: '1', transform: 'translateY(0) scale(1)' },
        },
        fadeIn: {
          '0%': { opacity: '0' },
          '100%': { opacity: '1' },
        },
        spinSlow: {
          '0%': { transform: 'rotate(0deg)' },
          '100%': { transform: 'rotate(360deg)' },
        },
      },
      animation: {
        shimmer: 'shimmer 1.8s ease-in-out infinite',
        pulseSoft: 'pulseSoft 1.8s ease-in-out infinite',
        floatIn: 'floatIn .22s cubic-bezier(.22,1,.36,1) both',
        fadeIn: 'fadeIn .2s ease-out both',
        spinSlow: 'spinSlow 2.4s linear infinite',
      },
    },
  },
  plugins: [],
}
