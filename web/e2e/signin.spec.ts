import { expect, test } from "@playwright/test";

const denied = { status: 401, contentType: "application/json", body: JSON.stringify({ error: { code: "unauthenticated", message: "sign in" } }) };

test("a 401 on the first load sends the whole page to the login with the address to return to", async ({ page }) => {
  await page.route("**/api/**", (route) => route.fulfill(denied));
  await page.route("**/auth/login**", (route) => route.fulfill({ status: 200, contentType: "text/html", body: "<title>login</title>" }));
  await page.goto("/agents?http=1&x=2");
  await page.waitForURL(/\/auth\/login\?next=/);
  expect(new URL(page.url()).searchParams.get("next")).toBe("/agents?http=1&x=2");
});

test("a sign-in that comes back to 401 is tried once, then the page says so", async ({ page }) => {
  let logins = 0;
  await page.route("**/api/**", (route) => route.fulfill(denied));
  await page.route("**/auth/login**", (route) => {
    logins++;
    return route.fulfill({ status: 303, headers: { location: "/agents?http=1" } });
  });
  await page.goto("/agents?http=1");
  await expect(page.getByRole("heading", { name: "Signing in did not work" })).toBeVisible();
  await expect(page.getByText("The service still does not know you.")).toBeVisible();
  expect(logins).toBe(1);
  await expect(page.getByRole("button", { name: "Try again" })).toBeVisible();
});
