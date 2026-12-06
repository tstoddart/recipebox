/** @type {import('tailwindcss').Config} */
module.exports = {
  darkMode: 'class',
  content: [
    './app/static/index.html',
    './app/static/app.js',
  ],
  theme: {
    extend: {
      fontFamily: {
        sans: ['"Plus Jakarta Sans"', 'ui-sans-serif', 'system-ui', '-apple-system', 'sans-serif'],
        serif: ['"Fraunces"', 'Georgia', 'Cambria', '"Times New Roman"', 'serif'],
      },
      colors: {
        brand: {
          50: '#FDF4F0',
          100: '#FBE5DC',
          200: '#F6C8B6',
          300: '#EEA184',
          400: '#E07A52',
          500: '#C85A32',
          600: '#B04A25',
          700: '#8F3A1C',
          800: '#743119',
          900: '#5E2917',
        },
        sage: {
          50: '#F2F6F3',
          100: '#E1EBE3',
          200: '#C3D7C8',
          300: '#9BBBA3',
          400: '#7CA386',
          500: '#4E6E58',
          600: '#3E5846',
          700: '#324739',
        },
        linen: {
          50: '#FAF7F2',
          100: '#F3EDE3',
          200: '#E8E0D4',
          300: '#D8CCBC',
          400: '#B8AA98',
        },
        espresso: {
          700: '#3A342E',
          800: '#2B2622',
          900: '#211E1B',
          950: '#161412',
        },
        ink: {
          400: '#A39A8F',
          500: '#6E655B',
          600: '#524B43',
          700: '#3B352F',
          900: '#1F1B16',
        },
      },
      boxShadow: {
        '2xs': '0 1px 2px 0 rgba(31, 27, 22, 0.04)',
        'xs': '0 1px 3px 0 rgba(31, 27, 22, 0.06)',
        'card': '0 2px 12px -2px rgba(31, 27, 22, 0.06), 0 1px 3px rgba(31, 27, 22, 0.04)',
        'sheet': '0 -8px 30px -6px rgba(22, 20, 18, 0.18)',
      },
    },
  },
  plugins: [],
};
