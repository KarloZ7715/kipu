// Calendar dates travel as YYYY-MM-DD strings and are never converted to the
// browser's time zone.

const bogotaDate = new Intl.DateTimeFormat('en-CA', {
  timeZone: 'America/Bogota',
  year: 'numeric',
  month: '2-digit',
  day: '2-digit',
})

const longDate = new Intl.DateTimeFormat('es-CO', {
  timeZone: 'UTC',
  day: 'numeric',
  month: 'long',
  year: 'numeric',
})

/** Today's date in Colombia, as YYYY-MM-DD. */
export function todayInColombia(): string {
  return bogotaDate.format(new Date())
}

/** The date `days` after a YYYY-MM-DD date. */
export function addDays(date: string, days: number): string {
  const d = new Date(`${date}T00:00:00Z`)
  d.setUTCDate(d.getUTCDate() + days)
  return d.toISOString().slice(0, 10)
}

/** The date `years` after a YYYY-MM-DD date. */
export function addYears(date: string, years: number): string {
  const d = new Date(`${date}T00:00:00Z`)
  d.setUTCFullYear(d.getUTCFullYear() + years)
  return d.toISOString().slice(0, 10)
}

/** The Colombian date of an instant, as YYYY-MM-DD. */
export function dateInColombia(instant: string): string {
  return bogotaDate.format(new Date(instant))
}

const shortDate = new Intl.DateTimeFormat('es-CO', {
  timeZone: 'UTC',
  day: 'numeric',
  month: 'short',
  year: 'numeric',
})

/** "2027-01-12" as "12 ene 2027". */
export function formatShortDate(date: string): string {
  return shortDate
    .format(new Date(`${date}T00:00:00Z`))
    .replace(/ de /g, ' ')
    .replace('.', '')
}

/** "2026-12-26" as "26 de diciembre de 2026". */
export function formatLongDate(date: string): string {
  return longDate.format(new Date(`${date}T00:00:00Z`))
}
