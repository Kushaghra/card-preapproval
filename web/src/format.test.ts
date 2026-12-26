import { dollars, percent, wholeNumber } from "./format";

test.each([
  ["92000", 92000],
  ["$92,000", 92000],
  [" 92 000 ", 92000],
  ["0", 0],
  ["", null],
  ["-5", null],
  ["12.50", null],
  ["1e5", null],
  ["lots", null],
  ["9999999999", null],
])("wholeNumber(%j) is %j", (text, want) => {
  expect(wholeNumber(text)).toBe(want);
});

test("money and rates", () => {
  expect(dollars(18400)).toBe("$18,400");
  expect(percent(2099)).toBe("20.99%");
});
