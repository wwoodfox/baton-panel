/** @type {import('tailwindcss').Config} */
export default {
  content: ['./index.html', './src/**/*.{ts,tsx}'],
  theme: {
    extend: {
      colors: {
        // 深色科技风调色板
        bg: {
          base: '#0a0e1a',     // 主背景
          card: '#111726',     // 卡片
          hover: '#1a2236',    // hover
          border: '#1f2a44',   // 边框
        },
        accent: {
          blue: '#3b82f6',
          cyan: '#06b6d4',
          DEFAULT: '#3b82f6',
        },
        muted: '#6b7a99',
      },
      fontFamily: {
        mono: ['JetBrains Mono', 'Menlo', 'Consolas', 'monospace'],
        sans: ['Inter', 'system-ui', 'sans-serif'],
      },
      boxShadow: {
        glow: '0 0 20px rgba(59,130,246,0.3)',
        'glow-cyan': '0 0 20px rgba(6,182,212,0.3)',
      },
      backgroundImage: {
        'gradient-accent': 'linear-gradient(135deg, #3b82f6 0%, #06b6d4 100%)',
      },
    },
  },
  plugins: [],
}
