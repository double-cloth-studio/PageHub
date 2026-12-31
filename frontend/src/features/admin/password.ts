export function newPasswordProblem(password: string): string {
  if (new TextEncoder().encode(password).length > 256) return "新密码不能超过 256 字节";
  if (Array.from(password).length < 6) return "新密码至少需要 6 个字符";
  if (password.trim() !== password || /[\r\n]/.test(password)) return "新密码不能包含换行或首尾空白";
  return "";
}
