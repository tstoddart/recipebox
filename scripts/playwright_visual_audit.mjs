/**
 * Repeatable Playwright visual & UX audit for The Recipe Box.
 * Can be passed to Playwright MCP (`browser_run_code_unsafe` with `filename`)
 * or imported into a Playwright test runner.
 */
export default async function audit(page, outputDir = '.playwright-mcp/audit') {
  const results = { consoleErrors: [], consoleWarnings: [], views: {} };

  page.on('console', (msg) => {
    if (msg.type() === 'error') results.consoleErrors.push(msg.text());
    if (msg.type() === 'warning') results.consoleWarnings.push(msg.text());
  });

  const measure = async (label) => {
    return await page.evaluate((lbl) => {
      const vw = window.innerWidth;
      const overflowX = document.documentElement.scrollWidth > vw;
      const clippedRight = Array.from(document.querySelectorAll('form input, form select, form button')).filter(el => {
        const r = el.getBoundingClientRect();
        const style = window.getComputedStyle(el);
        return r.width > 0 && r.height > 0 && style.visibility !== 'hidden' && r.right > vw + 1;
      }).length;
      const pills = document.querySelectorAll('button[class*="rounded-full"]').length;
      const navVisible = (() => {
        const nav = document.querySelector('nav');
        if (!nav) return false;
        const s = window.getComputedStyle(nav);
        return s.display !== 'none' && nav.getBoundingClientRect().height > 0;
      })();
      return { label: lbl, vw, overflowX, clippedRight, pills, bottomNavVisible: navVisible };
    }, label);
  };

  // Clear saved theme so we verify the new light-mode default first
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto('http://127.0.0.1:8000/', { waitUntil: 'networkidle' });
  await page.evaluate(() => localStorage.removeItem('chef_theme'));
  await page.reload({ waitUntil: 'networkidle' });
  await page.waitForTimeout(500);

  results.views.mobile_recipes_light = await measure('mobile_recipes_light');
  await page.screenshot({ path: `${outputDir}/after_mobile_recipes_light.png` });

  // Toggle to dark mode to verify warm espresso theme
  await page.locator('header button[aria-label*="dark mode"]').click();
  await page.waitForTimeout(300);
  await page.screenshot({ path: `${outputDir}/after_mobile_recipes_dark.png` });
  // Back to light mode for remaining captures
  await page.locator('header button[aria-label*="light mode"]').click();
  await page.waitForTimeout(300);

  // Recipe detail + Cook Mode
  await page.locator('section article').first().click();
  await page.waitForTimeout(400);
  results.views.mobile_recipe_detail = await measure('mobile_recipe_detail');
  await page.screenshot({ path: `${outputDir}/after_mobile_recipe_detail.png` });

  await page.locator('div[x-show="recipeModalOpen"] button:has-text("Cook mode")').click();
  await page.waitForTimeout(300);
  await page.screenshot({ path: `${outputDir}/after_mobile_cook_mode.png` });
  await page.locator('div[x-show="recipeModalOpen"] button:has-text("Back")').click();
  await page.waitForTimeout(300);

  // Planner
  await page.locator('nav button:has-text("Planner")').click();
  await page.waitForTimeout(400);
  results.views.mobile_planner = await measure('mobile_planner');
  await page.screenshot({ path: `${outputDir}/after_mobile_planner.png` });

  // Groceries
  await page.locator('nav button:has-text("Groceries")').click();
  await page.waitForTimeout(400);
  results.views.mobile_groceries = await measure('mobile_groceries');
  await page.screenshot({ path: `${outputDir}/after_mobile_groceries.png` });

  // Chef Chat
  await page.locator('nav button:has-text("Chef")').click();
  await page.waitForTimeout(400);
  results.views.mobile_chat = await measure('mobile_chat');
  await page.screenshot({ path: `${outputDir}/after_mobile_chat.png` });

  // Import Bottom Sheet
  await page.locator('header button[aria-label="Add recipe"]').click();
  await page.waitForTimeout(300);
  await page.screenshot({ path: `${outputDir}/after_mobile_import.png` });

  // === DESKTOP (1440x900) ===
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto('http://127.0.0.1:8000/', { waitUntil: 'networkidle' });
  await page.waitForTimeout(500);

  results.views.desktop_recipes_light = await measure('desktop_recipes_light');
  await page.screenshot({ path: `${outputDir}/after_desktop_recipes_light.png` });

  // Recipe detail on desktop (2-column split)
  await page.locator('section article').first().click();
  await page.waitForTimeout(400);
  await page.screenshot({ path: `${outputDir}/after_desktop_recipe_detail.png` });
  await page.locator('div[x-show="recipeModalOpen"] button:has-text("Back")').click();
  await page.waitForTimeout(300);

  // Planner on desktop (3-col grid)
  await page.locator('header button:has-text("Planner")').click();
  await page.waitForTimeout(400);
  results.views.desktop_planner = await measure('desktop_planner');
  await page.screenshot({ path: `${outputDir}/after_desktop_planner.png` });

  // Groceries on desktop (2-col grid)
  await page.locator('header button:has-text("Groceries")').click();
  await page.waitForTimeout(400);
  results.views.desktop_groceries = await measure('desktop_groceries');
  await page.screenshot({ path: `${outputDir}/after_desktop_groceries.png` });

  // Chef Chat on desktop
  await page.locator('header button:has-text("Chef")').click();
  await page.waitForTimeout(400);
  results.views.desktop_chat = await measure('desktop_chat');
  await page.screenshot({ path: `${outputDir}/after_desktop_chat.png` });

  return results;
}
