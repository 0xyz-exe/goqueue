import { test, expect } from '@playwright/test';
import fs from 'node:fs/promises';
import { readFileSync } from 'node:fs';

async function signIn(page, value) {
  await page.goto('/login');
  await page.getByLabel('API key').fill(value);
  await page.getByRole('button', { name: 'Sign in' }).click();
}

test('login, PostgreSQL dashboard, themes, responsive views and screenshots', async ({ page }) => {
  if (!process.env.GOQUEUE_API_KEY) throw new Error('GOQUEUE_API_KEY file must be set by the isolated E2E workflow');
  const key = readFileSync(process.env.GOQUEUE_API_KEY, 'utf8').trim();
  if (!key) throw new Error('GOQUEUE_API_KEY file is empty');
  await fs.mkdir('docs/screenshots', { recursive: true });
  await page.setViewportSize({ width: 1440, height: 1000 });
  await page.goto('/dashboard');
  await expect(page).toHaveURL(/\/login$/);
  await expect(page.getByLabel('API key')).toBeVisible();
  await page.screenshot({ path: 'docs/screenshots/03-login.png', fullPage: true });

  await signIn(page, `${key}-invalid`);
  await expect(page.getByText('Invalid credentials')).toBeVisible();
  await signIn(page, key);
  await expect(page).toHaveURL(/\/dashboard$/);
  await expect(page.getByRole('heading', { name: 'Queue overview' })).toBeVisible();
  await expect(page.getByText('Persisted records')).toBeVisible();
  await expect(page.locator('.card')).toHaveCount(8);
  await expect(page.locator('.recent .row')).toHaveCount(3);
  await expect(page.getByText('json.transform')).toBeVisible();
  await page.screenshot({ path: 'docs/screenshots/01-overview-dark.png', fullPage: true });

  await page.getByRole('button', { name: 'Light theme' }).click();
  await expect(page.locator('body')).toHaveAttribute('data-theme', 'light');
  await expect(page.getByRole('button', { name: 'Dark theme' })).toBeVisible();
  await page.screenshot({ path: 'docs/screenshots/02-overview-light.png', fullPage: true });

  await page.setViewportSize({ width: 390, height: 844 });
  await page.getByRole('button', { name: 'Dark theme' }).click();
  await expect(page.locator('body')).toHaveAttribute('data-theme', 'dark');
  await expect(page.getByRole('heading', { name: 'Queue overview' })).toBeVisible();
  await page.screenshot({ path: 'docs/screenshots/04-mobile-dark.png', fullPage: true });
  await page.getByRole('button', { name: 'Light theme' }).click();
  await page.screenshot({ path: 'docs/screenshots/05-mobile-light.png', fullPage: true });

  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(390);
});
