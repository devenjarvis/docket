import { minorUnits } from "./currency";

/** Converts a settlement amount to the currency's minor unit. */
export function toMinor(amount: number, currency: string): number {
  const scale = 10 ** minorUnits(currency);
  return Math.round(amount * scale);
}

/** Converts back from the minor unit, for display only. */
export function fromMinor(minor: number, currency: string): number {
  return minor / 10 ** minorUnits(currency);
}
