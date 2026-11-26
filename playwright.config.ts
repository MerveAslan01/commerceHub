import {defineConfig,devices} from '@playwright/test';
export default defineConfig({
 testDir:'./tests/e2e',timeout:60000,expect:{timeout:15000},workers:1,
 use:{...devices['Desktop Chrome'],baseURL:process.env.STOREFRONT_URL??'http://localhost:3000',
   trace:'retain-on-failure',launchOptions:{executablePath:process.env.PLAYWRIGHT_CHROME_PATH}},
 reporter:'list'
});
