import { defineConfig } from 'vite';

// Entwicklung: `docker compose up frontend` → http://localhost:5173/play/ (mit Hot Reload).
// Build:       `docker compose run --rm frontend npm run build` → web/play/, ausgeliefert vom Go-Server.
export default defineConfig({
  base: '/play/',
  build: {
    outDir: '../web/play',
    emptyOutDir: true,
    // Zwei Seiten: das Spiel (/play/) und der Netz-Inspektor (/play/inspector/)
    rollupOptions: { input: { main: 'index.html', inspector: 'inspector/index.html' } },
  },
  server: {
    host: true,
    port: 5173,
    // Unter Docker Desktop (Windows) kommen Dateiänderungen nicht als Events an – daher Polling.
    watch: { usePolling: true, interval: 300 },
    proxy: {
      '/api': process.env.API_URL ?? 'http://localhost:8080',
      '/auth': process.env.API_URL ?? 'http://localhost:8080', // Anmeldung über OAuth-Anbieter
    },
  },
});
