export const plural = (n: number, noun: string) =>
  n === 1 ? noun : `${noun}s`;

export const count = (n: number, noun: string) => `${n} ${plural(n, noun)}`;
