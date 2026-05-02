/** @type {import('tailwindcss').Config} */
export default {
  content: ["./index.html", "./src/**/*.{ts,tsx}"],
  theme: {
    extend: {
      fontFamily: {
        mono: ["ui-monospace", "SFMono-Regular", "Menlo", "monospace"],
        serif: ["Iowan Old Style", "Palatino Linotype", "Book Antiqua", "Palatino", "serif"]
      }
    }
  },
  plugins: []
};
