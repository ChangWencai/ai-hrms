import { fileURLToPath, URL } from 'node:url'
import { defineConfig } from 'vitest/config'
import vue from '@vitejs/plugin-vue'

export default defineConfig({
  plugins: [vue()],
  resolve: {
    alias: {
      '@': fileURLToPath(new URL('./src', import.meta.url)),
    },
  },
  test: {
    environment: 'jsdom',
    globals: false,
    include: ['tests/**/*.spec.ts'],
    setupFiles: ['./tests/setup.ts'],
    env: {
      VITE_USE_MOCK: 'true',
      VITE_API_BASE_URL: '',
      VITE_APP_NAME: 'AI Native HR',
    },
    server: {
      deps: {
        inline: ['element-plus'],
      },
    },
  },
})
