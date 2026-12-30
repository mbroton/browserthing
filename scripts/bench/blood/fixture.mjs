import { readFile } from 'node:fs/promises';
import { createServer } from 'node:http';
import { extname } from 'node:path';
import { setTimeout as sleep } from 'node:timers/promises';

const shop = `<!doctype html><title>Store</title>
  <input id="sku"><button>Check stock</button><output></output>
  <script src="/shop.js"></script>`;
const shopScript = `
  document.querySelector('button').onclick = async () => {
    const id = document.querySelector('#sku').value;
    const product = await (await fetch('/stock/' + id)).json();
    document.querySelector('output').textContent = product.name + ' · ' + product.stock + ' left';
  };`;
const report = `<!doctype html><title>Orders</title>
  <input id="store"><button>Run</button><output></output>
  <script>
    document.querySelector('button').onclick = async () => {
      const store = Number(document.querySelector('#store').value);
      const orders = await (await fetch('/orders')).json();
      const rows = orders.filter(row => row.store === store).sort((a, b) => b.total - a.total);
      const total = rows.reduce((sum, row) => sum + row.total, 0);
      document.querySelector('output').textContent = [rows.length, total, rows[0].total].join('/');
    };
  </script>`;
const orders = JSON.stringify(Array.from({ length: 10000 }, (_, i) =>
  ({ store: i % 10, total: i % 100 + 1 })));
const types = { '.js': 'text/javascript', '.css': 'text/css', '.svg': 'image/svg+xml', '.woff2': 'font/woff2' };

createServer(async (req, res) => {
  const path = new URL(req.url, 'http://fixture').pathname;
  const send = (body, type = 'text/html') => res.writeHead(200, {
    'Content-Type': type + '; charset=utf-8', 'Cache-Control': 'no-store',
  }).end(body);
  if (path === '/shop') return send(shop);
  if (path === '/shop.js') return send(shopScript, 'text/javascript');
  if (path === '/report') return send(report);
  if (path === '/orders') return send(orders, 'application/json');
  if (/^\/stock\/\d+$/.test(path)) {
    const id = Number(path.slice(7));
    await sleep(200);
    return send(JSON.stringify({ name: 'Item ' + id, stock: 100 - id }), 'application/json');
  }
  if (path.startsWith('/browserthing/')) {
    try {
      const file = path.endsWith('/') ? path + 'index.html' : path;
      return send(await readFile(file), types[extname(file)]);
    } catch {}
  }
  res.writeHead(404).end();
}).listen(8000);
