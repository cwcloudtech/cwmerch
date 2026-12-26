// NEW_PASSWORD: the props of a field where a new password is chosen. The
// browser's / password manager's generator (Safari, iCloud Keychain,
// Chromium) reads passwordrules, so that the password it suggests meets the
// API's policy (utils.IsPasswordValid: 8+ characters, an uppercase and a
// lowercase letter, a special character); it suggests longer ones (16), with
// a digit too.
export const PASSWORD_MIN_LENGTH = 8;

export const NEW_PASSWORD = {
  autoComplete: "new-password",
  minLength: PASSWORD_MIN_LENGTH,
  passwordrules: "minlength: 16; required: lower; required: upper; required: digit; required: [-_!@#$%&*?.+=];",
};
