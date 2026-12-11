import AxeBuilder from '@axe-core/playwright';
import { expect, test } from '@playwright/test';

async function signIn(page, username = 'requester') {
  await page.goto('/en/login');
  await page.getByLabel('Username').fill(username);
  await page.getByLabel('Password').fill((username === 'requester'
    ? process.env.REQUESTER_PASSWORD : process.env.APPROVER_PASSWORD) ?? '');
  await page.getByRole('button', { name: 'Sign in' }).click();
  await expect(page.getByRole('heading', { name: 'Maintenance overview' })).toBeVisible();
}

test('overview supports keyboard navigation and automated accessibility checks', async ({ page }) => {
  await signIn(page);
  await page.keyboard.press('Tab');
  await expect(page.getByRole('link', { name: 'Skip to main content' })).toBeFocused();
  await page.keyboard.press('Enter');
  await expect(page.getByRole('main')).toBeFocused();
  const results = await new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa']).analyze();
  expect(results.violations).toEqual([]);
  await expect(page.getByRole('table').getByText('Schedule conflict')).toBeVisible();
});

test('htmx filters preserve the document, URL and localized mobile view', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await signIn(page);
  await page.getByRole('navigation', { name: 'Workspace navigation' }).getByRole('link', { name: 'Schedule', exact: true }).click();
  await page.evaluate(() => { window.changeWindowMarker = true; });
  await page.getByRole('combobox', { name: 'Service', exact: true }).selectOption('2');
  await page.getByRole('combobox', { name: 'Time zone', exact: true }).selectOption('UTC');
  const responsePromise = page.waitForResponse((response) => response.url().includes('/schedule?') && response.status() === 200);
  await page.getByRole('button', { name: 'Apply filters' }).click();
  const response = await responsePromise;
  expect(response.request().headers()['hx-request']).toBe('true');
  await expect(page.getByRole('table').getByRole('link', { name: 'Portal cache policy rollout' })).toBeVisible();
  await expect(page.getByRole('table').getByText('Rotate payment signing keys')).toHaveCount(0);
  expect(await page.evaluate(() => window.changeWindowMarker)).toBe(true);
  await expect(page).toHaveURL(/service=2/);
  await page.getByRole('link', { name: 'TR (Türkçe)' }).click();
  await expect(page.locator('html')).toHaveAttribute('lang', 'tr');
  await expect(page.getByRole('heading', { name: 'Bakım takvimi' })).toBeVisible();
  await expect(page.getByRole('table').getByRole('link', { name: 'Portal önbellek politikasını dağıt' })).toBeVisible();
  await expect(page.getByRole('combobox', { name: 'Saat dilimi', exact: true })).toHaveValue('UTC');
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(390);
});

test('staff approval blocks an overlapping request and records the final decision', async ({ browser, baseURL }) => {
  const requester = await browser.newPage({ baseURL });
  const approver = await browser.newPage({ baseURL });
  const start = new Date(Date.now() + 12 * 86400_000 + Math.floor(Math.random() * 5 * 86400_000));
  const end = new Date(start.getTime() + 60 * 60_000);
  const suffix = Date.now().toString();
  const firstTitle = 'First maintenance ' + suffix;
  const secondTitle = 'Overlapping maintenance ' + suffix;
  try {
    await signIn(requester);
    async function propose(title) {
      await requester.goto('/en/changes/new');
      await requester.getByLabel('Change title').fill(title);
      await requester.getByRole('combobox', { name: 'Service', exact: true }).selectOption('3');
      await requester.getByRole('combobox', { name: 'Time zone', exact: true }).selectOption('UTC');
      await requester.getByLabel('Starts at').fill(start.toISOString().slice(0, 16));
      await requester.getByLabel('Ends at').fill(end.toISOString().slice(0, 16));
      await requester.getByLabel('Reason for change').fill('Update the fictional data platform safely.');
      await requester.getByLabel('Rollback plan').fill('Restore the previous configuration and check logs.');
      await requester.getByRole('button', { name: 'Submit request' }).click();
      await expect(requester.getByRole('heading', { name: title })).toBeVisible();
      return requester.url().split('?')[0];
    }
    const first = await propose(firstTitle);
    const second = await propose(secondTitle);
    await expect(requester.getByRole('button', { name: 'Approve window' })).toHaveCount(0);

    const noCsrf = await requester.request.post(second, { form: { action: 'approved', note: 'Forged confirmation' } });
    expect(noCsrf.status()).toBe(403);

    await signIn(approver, 'approver');
    await approver.goto(first);
    await approver.getByLabel('Decision note').fill('Validated rollback and on-call availability.');
    await approver.getByRole('button', { name: 'Approve window' }).click();
    await expect(approver.getByRole('status')).toHaveText('Decision recorded.');
    await expect(approver.getByRole('region', { name: 'Approval history' }).getByText('Approved', { exact: true })).toBeVisible();

    await approver.goto(second);
    await expect(approver.getByText('This request overlaps an approved window for the same service.')).toBeVisible();
    await approver.getByLabel('Decision note').fill('This request overlaps another approved change.');
    await approver.getByRole('button', { name: 'Approve window' }).click();
    await expect(approver.getByRole('alert')).toHaveText('An approved window already overlaps this time for the service.');
    await approver.getByRole('button', { name: 'Decline request' }).click();
    await expect(approver.getByRole('region', { name: 'Approval history' }).getByText('Declined', { exact: true })).toBeVisible();
    await expect(approver.getByRole('region', { name: 'Approval history' }).getByText('Approved', { exact: true })).toHaveCount(0);

    await approver.goto(first);
    await approver.getByLabel('Decision note').fill('Release the browser test maintenance window.');
    await approver.getByRole('button', { name: 'Cancel window' }).click();
    await expect(approver.getByRole('region', { name: 'Approval history' }).getByText('Cancelled', { exact: true })).toBeVisible();
  } finally { await Promise.all([requester.close(), approver.close()]); }
});
