import assert from 'node:assert/strict';

async function quotes(page, path) {
  const response = await page.goto('https://quotes.toscrape.com' + path);
  assert.equal(response.status(), 200);
  assert.deepEqual(await page.locator('.quote .author').allTextContents(), [
    'Albert Einstein', 'J.K. Rowling', 'Albert Einstein', 'Jane Austen', 'Marilyn Monroe',
    'Albert Einstein', 'André Gide', 'Thomas A. Edison', 'Eleanor Roosevelt', 'Steve Martin',
  ]);
}

export const live = {
  static: page => quotes(page, '/'),
  jquery: page => quotes(page, '/js/'),
  async books(page) {
    const response = await page.goto('https://books.toscrape.com/');
    assert.equal(response.status(), 200);
    const titles = page.locator('.product_pod h3 a');
    assert.equal(await titles.count(), 20);
    assert.equal(await titles.first().getAttribute('title'), 'A Light in the Attic');
    assert.equal(await page.locator('.product_price .price_color').first().textContent(), '£51.77');
  },
  async react(page) {
    const response = await page.goto('https://demo.playwright.dev/todomvc/');
    assert.equal(response.status(), 200);
    const field = page.locator('.new-todo');
    await field.fill('check catalog');
    await field.press('Enter');
    await page.locator('.todo-list .toggle').check();
    await page.reload();
    assert.deepEqual(await page.locator('.todo-list .completed label').allTextContents(), ['check catalog']);
  },
};
