import assert from 'node:assert/strict';
import { chromium } from 'playwright-core';

for (const [name, query] of [['Blood Browser', '?pool=blood'], ['Chromium', '']]) {
    const browser = await chromium.connect(`ws://server:8080/${query}`, { timeout: 15000 });
    try {
        const page = await browser.newPage();
        await page.setContent('<button onclick="this.textContent=6*7">Calculate</button>');
        await page.click('button', { timeout: 5000 });
        assert.equal(await page.textContent('button'), '42');
        console.log(`${name} passed (6 × 7 = 42)`);
    } finally {
        await browser.close();
    }
}
