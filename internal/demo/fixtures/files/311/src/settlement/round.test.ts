import { toMinor } from "./round";

test("converts whole amounts", () => {
  expect(toMinor(12, "USD")).toBe(1200);
});

test("rounds a fraction of a cent instead of dropping it", () => {
  expect(toMinor(10.019, "USD")).toBe(1002);
  expect(toMinor(1.5, "JPY")).toBe(2);
});
