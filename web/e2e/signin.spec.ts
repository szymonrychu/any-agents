import { expect, test } from "./fixtures";

test("a 401 on the first load sends the whole page to the login with the address to return to", async ({ page }) => {
  await page.route("**/api/**", (route) => route.fulfill({ status: 401, contentType: "application/json", body: JSON.stringify({ error: { code: "unauthenticated", message: "sign in" } }) }));
  await page.route("**/auth/login**", (route) => route.fulfill({ status: 200, contentType: "text/html", body: "<title>login</title>" }));
  await page.goto("/agents?http=1&x=2");
  await page.waitForURL(/\/auth\/login\?next=/);
  const next = new URL(page.url()).searchParams.get("next");
  expect(next).toBe("/agents?http=1&x=2");
});
