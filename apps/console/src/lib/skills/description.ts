export function containsSkillDescriptionText(value: string): boolean {
  return /[^\p{Z}\p{Cc}\p{Cf}]/u.test(value);
}
