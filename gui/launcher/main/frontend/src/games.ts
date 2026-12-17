/**
 * How the launcher names a game, which is not how the configuration names it.
 *
 * The catalog in common/game keeps the identifiers and short codes every
 * configuration file, flag and log line uses. A person reads a title and its
 * edition, and the card carries a mark instead of a generic icon, so the two are
 * separate: the identifier stays the identity, this is only what is painted.
 */
export interface GamePresentation {
  /** The title without its edition, e.g. "Age of Empires II". */
  title: string
  /** The edition the title is, e.g. "Definitive Edition (DE)". */
  edition: string
  /** The mark on the card: the roman numeral, or the letter of the myth title. */
  mark: string
}

const PRESENTATION: Record<string, GamePresentation> = {
  age1: { title: 'Age of Empires', edition: 'Definitive Edition (DE)', mark: 'I' },
  age2: { title: 'Age of Empires II', edition: 'Definitive Edition (DE)', mark: 'II' },
  age3: { title: 'Age of Empires III', edition: 'Definitive Edition (DE)', mark: 'III' },
  age4: { title: 'Age of Empires IV', edition: 'Anniversary Edition (AE)', mark: 'IV' },
  athens: { title: 'Age of Mythology', edition: 'Retold', mark: 'M' },
  'dow1-de': { title: 'Dawn of War', edition: 'Definitive Edition (DE)', mark: 'W' },
}

/**
 * presentationOf returns how a game is painted. A game the catalog gains before
 * this map does still gets a card: its identifier is what it shows.
 */
export function presentationOf(id: string): GamePresentation {
  return PRESENTATION[id] ?? { title: id, edition: '', mark: id.slice(0, 2).toUpperCase() }
}
