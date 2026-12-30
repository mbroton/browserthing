import assert from 'node:assert/strict';

const stock = { 13: 87, 78: 22, 24: 76, 56: 44, 89: 11 };
const totals = { 13: '1000/49000/94', 78: '1000/54000/99', 24: '1000/50000/95',
  56: '1000/52000/97', 89: '1000/55000/100' };

async function visit(page, path) {
  const response = await page.goto('http://fixture:8000' + path);
  assert.equal(response.status(), 200);
}

async function submit(page, path, value, api, expected) {
  await visit(page, path);
  await page.fill('input', String(value));
  const [response] = await Promise.all([
    page.waitForResponse('http://fixture:8000' + api),
    page.click('button'),
  ]);
  assert.equal(response.status(), 200);
  await page.locator('output:not(:empty)').waitFor();
  assert.equal(await page.textContent('output'), expected);
}

export const local = {
  async inline(page, id) {
    await page.setContent(`<!doctype html>
      <input id="filter"><button>Find</button><ul></ul>
      <script>
        const products = Array.from({ length: 100 }, (_, id) => 'Product ' + id);
        function show(items) {
          document.querySelector('ul').innerHTML = items.map(name => '<li>' + name + '</li>').join('');
        }
        show(products);
        document.querySelector('button').onclick = () =>
          show(products.filter(name => name === document.querySelector('#filter').value));
      </script>`);
    const items = page.locator('li');
    assert.equal(await items.count(), 100);
    await page.fill('#filter', `Product ${id}`);
    await page.click('button');
    assert.deepEqual(await items.allTextContents(), [`Product ${id}`]);
  },
  stock: (page, id) => submit(page, '/shop', id, '/stock/' + id, `Item ${id} · ${stock[id]} left`),
  report: (page, id) => submit(page, '/report', id % 10, '/orders', totals[id]),
  async docs(page) {
    const loaded = new Set();
    page.on('response', r => {
      if (r.status() === 200) loaded.add(r.url());
    });
    await visit(page, '/browserthing/docs/scaling/');
    assert.equal(await page.locator('h1').textContent(), 'Scaling');
    await page.locator('#starlight__search input').waitFor({ state: 'attached' });
    const assets = await page.evaluate(async () => {
      await document.fonts.ready;
      return [...document.querySelectorAll('script[src], link[rel="stylesheet"]')].map(el => el.src || el.href);
    });
    assert.ok(assets.length >= 9);
    for (const asset of assets) assert.ok(loaded.has(asset), 'Missing asset ' + asset);
    const theme = page.locator('starlight-theme-select select:visible').first();
    for (const value of ['dark', 'light']) {
      await theme.selectOption(value);
      assert.equal(await page.locator('html').getAttribute('data-theme'), value);
    }
    return [...loaded].map(url => new URL(url).pathname).sort();
  },
};
