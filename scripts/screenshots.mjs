import { existsSync } from 'node:fs';
import { mkdir } from 'node:fs/promises';
import { chromium } from 'playwright';

if (existsSync('.env')) process.loadEnvFile('.env');
const baseURL = process.env.CW_TEST_URL ?? 'http://127.0.0.1:4203';
const output = 'docs/screenshots/';
const browser = await chromium.launch();
await mkdir(output, { recursive: true });

async function login(page, language, account, password) {
  await page.goto('/' + language + '/login');
  await page.locator('input[name=username]').fill(account);
  await page.locator('input[name=password]').fill(password ?? '');
  await page.locator('button[type=submit]').click();
  await page.locator('.metrics').waitFor();
}

async function capture(page, name, fullPage = true) {
  await page.evaluate(async () => {
    await document.fonts.ready;
    await Promise.all([...document.images].map(image => image.decode()));
  });
  await page.screenshot({ path: output + name + '.png', fullPage, animations: 'disabled' });
}

try {
  const desktop = await browser.newPage({ baseURL, viewport: { width: 1440, height: 1000 } });
  await login(desktop, 'en', 'requester', process.env.REQUESTER_PASSWORD);
  await capture(desktop, 'overview-en');
  const reviewer = await browser.newPage({ baseURL, viewport: { width: 1440, height: 900 } });
  await login(reviewer, 'en', 'approver', process.env.APPROVER_PASSWORD);
  await reviewer.getByRole('link', { name: 'Refresh payment gateway certificates' }).click();
  await reviewer.getByRole('heading', { name: 'Record a decision' }).waitFor();
  await capture(reviewer, 'review-en');
  const mobile = await browser.newPage({ baseURL, viewport: { width: 390, height: 844 }, isMobile: true, hasTouch: true });
  await login(mobile, 'tr', 'requester', process.env.REQUESTER_PASSWORD);
  await capture(mobile, 'overview-tr-mobile', false);
} finally { await browser.close(); }
