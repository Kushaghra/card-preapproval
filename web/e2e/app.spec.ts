import AxeBuilder from "@axe-core/playwright";
import { expect, test, type Page } from "@playwright/test";

async function check(page: Page, person: string) {
  await page.goto("/");
  await page.getByRole("radio", { name: new RegExp(person) }).check();
  await page.getByRole("button", { name: "Check my cards" }).click();
}

const noAccessibilityProblems = async (page: Page) =>
  expect((await new AxeBuilder({ page }).analyze()).violations).toEqual([]);

test("check, apply, reload", async ({ page }) => {
  await page.goto("/");
  await expect(page.getByRole("button", { name: "Check my cards" })).toBeVisible();
  await noAccessibilityProblems(page);

  await check(page, "Maya");
  await expect(page.getByRole("heading", { level: 1 })).toHaveText("Maya is pre-approved for 3 cards");
  await noAccessibilityProblems(page);

  await page.getByRole("button", { name: "Apply for Alder Everyday" }).click();
  await expect(page.getByRole("status")).toContainText("Application received for Alder Everyday");
  const message = await page.getByRole("status").textContent();
  await page.reload();
  await expect(page.getByRole("status")).toHaveText(message!);
  await expect(page.getByRole("button", { name: /Apply for/ })).toHaveCount(0);
});

test("a refusal gives an income that really is enough", async ({ page }) => {
  await check(page, "Marcus");
  await expect(page.getByRole("heading", { level: 1 })).toContainText("not pre-approved");
  const reason = await page.locator("li.card", { hasText: "Alder Everyday" }).locator(".reasons").textContent();
  const income = /yearly income of at least \$([\d,]+)/.exec(reason!)![1]!;

  await page.getByRole("button", { name: "Change the answers" }).click();
  await page.getByLabel("Yearly income").fill(income);
  await page.getByRole("button", { name: "Check my cards" }).click();
  await expect(page.getByRole("button", { name: "Apply for Alder Everyday" })).toBeVisible();
});

test("a bureau outage is explained and saves nothing", async ({ page }) => {
  await check(page, "Bureau outage");
  await expect(page.getByRole("alert")).toContainText("no check was made");
  await expect(page).toHaveURL(/\/(#.*)?$/);
});

test("the page never scrolls sideways", async ({ page }) => {
  await check(page, "Tom");
  await page.getByText("How this was decided").first().click();
  const extra = await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth);
  expect(extra).toBeLessThanOrEqual(0);
});
