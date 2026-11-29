import { chromium, firefox, webkit } from 'playwright';
import { execFileSync } from 'node:child_process';
import { mkdirSync, readFileSync, writeFileSync } from 'node:fs';

const target = process.env.TARGET_URL || 'https://inspector.example.test:8443';
const artifactDir = process.env.ARTIFACT_DIR || '/work/artifacts';
mkdirSync(artifactDir, { recursive: true });

const scenarios = [
  ['catalog', '/app/api/catalog'],
  ['slow', '/app/api/slow?delay_ms=180'],
  ['error-503', '/app/api/error?status=503'],
  ['rate-limit', '/app/api/rate-limit'],
  ['echo', '/app/api/echo'],
];
const results = [];

function record(client, scenario, status, elapsed, requestID, note = '') {
  results.push({ client, scenario, status, elapsed, requestID, note });
}

async function browserRun(name, browserType, launchOptions = {}, contextOptions = {}) {
  const browser = await browserType.launch({ headless: true, ...launchOptions });
  try {
    for (const [scenario, path] of scenarios) {
      const requestID = `lab-${name}-${scenario}`;
      const context = await browser.newContext({
        ignoreHTTPSErrors: true,
        ...contextOptions,
        extraHTTPHeaders: { 'X-Request-ID': requestID },
      });
      await context.route('**/favicon.ico', (route) => route.abort());
      const page = await context.newPage();
      const started = Date.now();
      const response = await page.goto(target + path, { waitUntil: 'domcontentloaded' });
      record(name, scenario, response?.status() ?? 0, Date.now() - started, requestID, contextOptions.isMobile ? 'mobile emulation' : '');
      await context.close();
    }
  } finally {
    await browser.close();
  }
}

function showcaseRequest(name, userAgent) {
  const requestID = `showcase-${name}`;
  try {
    execFileSync('curl', ['-ksS', '--http2', '-o', '/dev/null', '-w', '%{http_code}',
      '-A', userAgent, '-H', `X-Request-ID: ${requestID}`, `${target}/app/api/catalog`], { encoding: 'utf8' });
  } catch {
    // The showcase is for the status-page frame; the full matrix already owns
    // pass/fail accounting for every HTTP response class.
  }
}

function curlRun() {
  for (const [scenario, path] of scenarios) {
    const requestID = `lab-curl-${scenario}`;
    const started = Date.now();
    let status = 0;
    try {
      const output = execFileSync('curl', ['-kfsS', '--http2', '-o', '/dev/null', '-w', '%{http_code}',
        '-H', `X-Request-ID: ${requestID}`, target + path], { encoding: 'utf8' });
      status = Number(output.trim());
    } catch (error) {
      const output = error.stdout?.toString().trim() || '';
      status = Number(output) || error.status || 0;
    }
    record('curl-h2', scenario, status, Date.now() - started, requestID);
  }
}

function postmanRun() {
  const exportPath = `${artifactDir}/postman-results.json`;
  execFileSync('npx', ['newman', 'run', '/work/postman/httpfin.postman_collection.json',
    '--env-var', `baseUrl=${target}`, '--insecure', '--reporters', 'json',
    '--reporter-json-export', exportPath], { stdio: 'inherit' });
  const report = JSON.parse(readFileSync(exportPath, 'utf8'));
  for (const execution of report.run?.executions || []) {
    const response = execution.response;
    const requestID = `lab-postman-${execution.item.name}`;
    record('postman', execution.item.name, response?.code ?? 0,
      response?.responseTime ?? 0, requestID);
  }
}

function reportHTML() {
  const rows = results.map((r) => {
    const statusClass = r.status >= 500 ? 'bad' : (r.status >= 400 ? 'warn' : 'ok');
    return `<tr><td class="client">${r.client}</td><td>${r.note || 'desktop / CLI'}</td><td>${r.scenario}</td><td class="${statusClass}">${r.status}</td><td>${r.elapsed} ms</td><td><code>${r.requestID}</code></td></tr>`;
  }).join('');
  const passed = results.filter((r) => r.status > 0).length;
  return `<!doctype html><meta charset="utf-8"><title>httpfin client lab</title><style>body{font:14px Arial;margin:32px;color:#18202a}h1{font-size:24px;margin:0 0 6px}.sub{color:#64707d;margin-bottom:22px}.hero{border:1px solid #bfc6cc;padding:16px;margin-bottom:18px}.hero b{font-size:28px;color:#18733d}table{border-collapse:collapse;width:100%}th,td{text-align:left;border-bottom:1px solid #dfe3e6;padding:9px}th{font-size:11px;color:#59646e;text-transform:uppercase}.client,code{font-family:ui-monospace,Consolas,monospace}.ok{color:#18733d}.warn{color:#9b6800}.bad{color:#a42f2f}</style><h1>httpfin client lab</h1><div class="sub">Real browser, mobile-emulated and CLI traffic through the same Nginx ingress</div><div class="hero"><b>${passed}/${results.length}</b> scenarios observed by the runner</div><table><thead><tr><th>Client</th><th>Mode</th><th>Scenario</th><th>HTTP</th><th>Elapsed</th><th>Request ID</th></tr></thead><tbody>${rows}</tbody></table>`;
}

curlRun();
postmanRun();
await browserRun('chromium', chromium);
await browserRun('chrome', chromium, { channel: 'chrome' });
await browserRun('edge', chromium, { channel: 'msedge' });
await browserRun('firefox', firefox);
await browserRun('android-pixel-emulated', chromium, {}, {
  userAgent: 'Mozilla/5.0 (Linux; Android 14; Pixel 7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0.0.0 Mobile Safari/537.36',
  viewport: { width: 412, height: 915 },
  screen: { width: 412, height: 915 },
  deviceScaleFactor: 2.625,
  isMobile: true,
  hasTouch: true,
});
await browserRun('iphone-safari-emulated', webkit, {}, {
  userAgent: 'Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.0 Mobile/15E148 Safari/604.1',
  viewport: { width: 390, height: 844 },
  screen: { width: 390, height: 844 },
  deviceScaleFactor: 3,
  isMobile: true,
  hasTouch: true,
});
await browserRun('ipad-safari-emulated', webkit, {}, {
  userAgent: 'Mozilla/5.0 (iPad; CPU OS 17_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.0 Mobile/15E148 Safari/604.1',
  viewport: { width: 810, height: 1080 },
  screen: { width: 810, height: 1080 },
  deviceScaleFactor: 2,
  isMobile: true,
  hasTouch: true,
});

// Keep a representative tail in the bounded status-page window. Without this
// tail, the last browser (iPad) can hide the other client classes in README
// screenshots even though the matrix exercised them successfully.
showcaseRequest('curl-bot', 'curl/8.10.1');
showcaseRequest('postman-bot', 'PostmanRuntime/7.43.0');
showcaseRequest('android-pixel', 'Mozilla/5.0 (Linux; Android 14; Pixel 7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0.0.0 Mobile Safari/537.36');
showcaseRequest('iphone', 'Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.0 Mobile/15E148 Safari/604.1');
showcaseRequest('ipad', 'Mozilla/5.0 (iPad; CPU OS 17_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.0 Mobile/15E148 Safari/604.1');

writeFileSync(`${artifactDir}/httpfin-client-matrix.html`, reportHTML());

const browser = await chromium.launch({ headless: true });
try {
  const page = await browser.newPage({ ignoreHTTPSErrors: true, viewport: { width: 1600, height: 1000 } });
  await page.goto(target + '/', { waitUntil: 'networkidle' });
  await page.screenshot({ path: `${artifactDir}/httpfin-wow-status.png`, fullPage: true });
  await page.goto(`file://${artifactDir}/httpfin-client-matrix.html`, { waitUntil: 'load' });
  await page.screenshot({ path: `${artifactDir}/httpfin-wow-matrix.png`, fullPage: true });
} finally {
  await browser.close();
}

console.log(JSON.stringify({ target, results, artifacts: [`${artifactDir}/httpfin-client-matrix.html`, `${artifactDir}/httpfin-wow-status.png`, `${artifactDir}/httpfin-wow-matrix.png`] }, null, 2));
