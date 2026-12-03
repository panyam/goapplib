import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { BasePage } from './BasePage';

// Header.html's drawer script toggles the drawer for apps without tsappkit.
// With a BasePage on the page too, one click must open the drawer once.
const headerHtml = readFileSync(resolve(__dirname, '../../templates/Header.html'), 'utf8');
const scripts = [...new DOMParser().parseFromString(headerHtml, 'text/html').querySelectorAll('script')].map((el) => el.textContent ?? '');
const drawerScript = scripts.find((s) => s.includes('header-actions-menu-btn'))!;

class TestPage extends BasePage {}

function mountMarkup() {
  document.body.innerHTML = `
    <button id="header-actions-menu-btn" type="button"></button>
    <div id="header-actions-drawer" class="hidden">
      <div class="header-drawer-backdrop"></div>
      <div class="header-drawer-container"><a href="/a">A</a></div>
    </div>`;
}

// Calls the script's DOMContentLoaded handler directly, so no listener outlives its test.
function runTemplateScript() {
  let onReady: (() => void) | undefined;
  const fakeDocument = {
    addEventListener: (type: string, fn: () => void) => { if (type === 'DOMContentLoaded') onReady = fn; },
    getElementById: (id: string) => document.getElementById(id),
  };
  new Function('document', drawerScript)(fakeDocument);
  onReady!();
}

const settle = () => new Promise((r) => setTimeout(r, 350));

describe('header drawer with Header.html and a BasePage', () => {
  let warn: ReturnType<typeof vi.spyOn>;
  beforeEach(() => {
    window.matchMedia ??= ((query: string) => ({ matches: false, media: query, addEventListener() {}, removeEventListener() {} })) as unknown as typeof window.matchMedia;
    warn = vi.spyOn(console, 'warn').mockImplementation(() => {});
    mountMarkup();
  });
  afterEach(() => warn.mockRestore());

  it.each([
    ['the template script binds first', () => { runTemplateScript(); new TestPage('page'); }],
    ['the page binds first', () => { new TestPage('page'); runTemplateScript(); }],
  ])('one click opens it and a second closes it when %s', async (_, bind) => {
    bind();
    const btn = document.getElementById('header-actions-menu-btn')!;
    const drawer = document.getElementById('header-actions-drawer')!;

    btn.click();
    await settle();
    expect([...drawer.classList]).toEqual(['open']);

    btn.click();
    await settle();
    expect([...drawer.classList]).toEqual(['hidden']);
  });

  it('the template script still works without a page', async () => {
    runTemplateScript();
    const btn = document.getElementById('header-actions-menu-btn')!;
    const drawer = document.getElementById('header-actions-drawer')!;
    btn.click();
    await settle();
    expect([...drawer.classList]).toEqual(['open']);
  });
});
