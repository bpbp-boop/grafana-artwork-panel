export interface SubjectPreset { id: string; label: string; synonyms: string[]; }

export const TAXONOMY_VERSION = '1';
export const SUBJECT_PRESETS: SubjectPreset[] = [
  { id: 'landscape', label: 'Landscape', synonyms: ['landscape', 'coast', 'mountain', 'river', 'pastoral'] },
  { id: 'maritime', label: 'Maritime', synonyms: ['maritime', 'marine', 'nautical'] },
  { id: 'vessel', label: 'Ships', synonyms: ['ship', 'ships', 'boat', 'vessel', 'frigate', 'barque'] },
  { id: 'harbour', label: 'Harbours and ports', synonyms: ['harbour', 'harbor', 'port', 'marina', 'dock'] },
  { id: 'settlement', label: 'Cities and towns', synonyms: ['city', 'town', 'village', 'settlement'] },
  { id: 'architecture', label: 'Architecture', synonyms: ['architecture', 'building', 'interior'] },
  { id: 'portrait', label: 'Portraits', synonyms: ['portrait', 'self-portrait', 'figure'] },
  { id: 'still-life', label: 'Still life', synonyms: ['still life', 'still-life', 'flower piece'] },
  { id: 'animal', label: 'Animals', synonyms: ['animal', 'bird', 'horse', 'dog', 'wildlife'] },
  { id: 'historical', label: 'Historical scenes', synonyms: ['history', 'historical', 'battle', 'event'] },
];

export const WORK_TYPES = ['painting', 'drawing', 'print', 'photograph', 'sculpture', 'textile', 'other'];
export const RELIGIOUS_TAGS = ['religious', 'biblical', 'devotional', 'mythological'];
