"use strict";

// Lets the server show times in the time zone of the browser.
const { timeZone } = Intl.DateTimeFormat().resolvedOptions();
document.cookie = `timezone=${timeZone}; path=/; max-age=31536000; samesite=lax`;
