/**
 * Tailwind stays as a utility layer, with colors and radii mapped to the CSS
 * variables in src/styles/tokens.css (frontend.md「技術做法」). Templates use
 * these names (bg-surface, text-muted, border-line …), never literal colors.
 * @type {import('tailwindcss').Config}
 */
module.exports = {
  content: ['./src/**/*.{html,ts}'],
  theme: {
    extend: {
      colors: {
        bg: 'var(--bg)',
        surface: 'var(--surface)',
        'surface-sunken': 'var(--surface-sunken)',
        line: 'var(--line)',
        text: 'var(--text)',
        muted: 'var(--text-muted)',
        disabled: 'var(--text-disabled)',
        accent: { DEFAULT: 'var(--accent)', hover: 'var(--accent-hover)' },
        'on-accent': 'var(--on-accent)',
        selected: 'var(--selected)',
        warn: { DEFAULT: 'var(--warn)', bg: 'var(--warn-bg)' },
        danger: { DEFAULT: 'var(--danger)', bg: 'var(--danger-bg)', text: 'var(--danger-text)' },
        info: { DEFAULT: 'var(--info)', bg: 'var(--info-bg)' },
      },
      borderRadius: {
        tag: 'var(--radius-tag)',
        input: 'var(--radius-input)',
        button: 'var(--radius-button)',
        card: 'var(--radius-card)',
        dialog: 'var(--radius-dialog)',
      },
      fontFamily: {
        sans: 'var(--font-sans)',
      },
      maxWidth: {
        page: 'var(--page-max)',
      },
    },
  },
  plugins: [],
};
