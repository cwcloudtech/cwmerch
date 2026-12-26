import { defaultUrlTransform } from "react-markdown";

// The links of the shop's own texts: react-markdown's safe ones (http, mailto,
// a path…) plus a phone number to call. Codes with * or # (operator services)
// stay out, like javascript: and data: addresses.
const PHONE = /^tel:\+?(?:[\d().-]|%20)+$/i;

export const shopUrlTransform = (url: string) => (PHONE.test(url) ? url : defaultUrlTransform(url));
