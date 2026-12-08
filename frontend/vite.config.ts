import tailwindcss from '@tailwindcss/vite';
import react from '@vitejs/plugin-react';
import { defineConfig } from 'vite';

export default defineConfig({
  plugins: [tailwindcss(), react()],
  server: {
    proxy: { '/api': process.env.CHAINLENS_API_URL || 'http://127.0.0.1:8080' },
  },
  preview: {
    proxy: { '/api': process.env.CHAINLENS_API_URL || 'http://127.0.0.1:8080' },
  },
});
