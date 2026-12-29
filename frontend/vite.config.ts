import { defineConfig } from 'vite';
import react from '@vitejs/plugin-react';


export default defineConfig({
  plugins: [react()],
  build: {
    outDir: new URL('../backend/public/dist', import.meta.url).pathname,
    emptyOutDir: true,
  },
  server: {
    port: 5173,
    proxy: {
      '/api': {
        target: 'http://localhost:5244',
        changeOrigin: true,
      },
      '/d': {
        target: 'http://localhost:5244',
        changeOrigin: true,
      },
      '/p': {
        target: 'http://localhost:5244',
        changeOrigin: true,
      },
      '/sp': {
        target: 'http://localhost:5244',
        changeOrigin: true,
      },
      '/sd': {
        target: 'http://localhost:5244',
        changeOrigin: true,
      },
    },
  },
});
