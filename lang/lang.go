package lang

import (
	"encoding/json"
	"maps"
	"strings"

	"github.com/samber/lo"
	"goyave.dev/goyave/v6/util/errwrap"
	"goyave.dev/goyave/v6/util/fsutil"
	"goyave.dev/goyave/v6/util/httputil"
)

// Languages container for all loaded languages.
//
// This structure is not protected for concurrent usage. Therefore, don't load
// more languages when this instance is expected to receive reads.
type Languages struct {
	languages map[string]*Language
	Default   string
}

// New create a [Languages] with preloaded default language "en-US".
//
// The default language can be replaced by modifying the [Languages.Default] field
// in the returned struct.
func New() *Languages {
	langKey := strings.ToLower(enUS.name)
	l := &Languages{
		languages: make(map[string]*Language, 2),
		Default:   langKey,
	}
	l.addLang(langKey, enUS.clone())
	return l
}

// LoadAllAvailableLanguages loads every available language directory.
// If the given FS implements [fsutil.WorkingDirFS], the directory
// used will be "<working directory>/resources/lang".
//
// The first variant of a language is used as the preferred variant in [Languages.DetectLanguage]
// if no variant is provided (e.g.: "fr" will match with "fr-FR" if "fr-FR" is the first french
// language loaded). The order depends on the given's filesystem ordering, usually sorted alphabetically.
// If you want to define the preferred variant manually, load the languages using [Languages.Load] in the
// desired order.
func (l *Languages) LoadAllAvailableLanguages(fs fsutil.FS) error {
	langDirectory := "."
	if wd, ok := fs.(fsutil.WorkingDirFS); ok {
		workingDir, err := wd.Getwd()
		if err != nil {
			return errwrap.New(err)
		}
		langDirectory = workingDir + "/resources/lang"
	}
	return l.LoadDirectory(fs, langDirectory)
}

// LoadDirectory loads every language directory in the given directory if it exists.
//
// The first variant of a language is used as the preferred variant in [Languages.DetectLanguage]
// if no variant is provided (e.g.: "fr" will match with "fr-FR" if "fr-FR" is the first french
// language loaded). The order depends on the given's filesystem ordering, usually sorted alphabetically.
// If you want to define the preferred variant manually, load the languages using [Languages.Load] in the
// desired order.
func (l *Languages) LoadDirectory(fs fsutil.FS, directory string) error {
	if !fsutil.IsDirectory(fs, directory) {
		return nil
	}

	files, err := fs.ReadDir(directory)
	if err != nil {
		return errwrap.New(err)
	}

	for _, f := range files {
		if f.IsDir() {
			path := lo.Ternary(directory == ".", f.Name(), directory+"/"+f.Name())
			if err := l.load(fs, f.Name(), path); err != nil {
				return err
			}
		}
	}
	return nil
}

// Load a language directory.
//
// Directory structure of a language directory:
//
//	en-UK
//	  ├─ locale.json     (contains the normal language lines)
//	  ├─ rules.json      (contains the validation messages)
//	  └─ fields.json     (contains the field names)
//
// Each file is optional.
func (l *Languages) Load(fs fsutil.FS, language, path string) error {
	if fsutil.IsDirectory(fs, path) {
		return l.load(fs, language, path)
	}

	return errwrap.Errorf("failed loading language \"%s\", directory \"%s\" doesn't exist or is not readable", language, path)
}

func (l *Languages) load(fs fsutil.FS, lang string, path string) error {
	langStruct := &Language{
		name:  lang,
		lines: map[string]string{},
		validation: validationLines{
			rules:  map[string]string{},
			fields: map[string]string{},
		},
	}
	if err := readLangFile(fs, path+"/locale.json", &langStruct.lines); err != nil {
		return err
	}
	if err := readLangFile(fs, path+"/rules.json", &langStruct.validation.rules); err != nil {
		return err
	}
	if err := readLangFile(fs, path+"/fields.json", &langStruct.validation.fields); err != nil {
		return err
	}

	langKey := strings.ToLower(lang) // Matching must be case-insensitive
	if existingLang, exists := l.languages[langKey]; exists {
		mergeLang(existingLang, langStruct)
	} else {
		l.addLang(langKey, langStruct)
	}
	return nil
}

func (l *Languages) addLang(key string, lang *Language) {
	l.languages[key] = lang

	// If the language is a variant, set it as parent language for lookup when no variant is provided in DetectLanguage
	parent, _, ok := strings.Cut(key, "-")
	if !ok {
		return
	}
	// Keep the exact language or first variant loaded.
	if _, exists := l.languages[parent]; exists {
		return
	}
	l.languages[parent] = lang
}

// GetLanguage returns a language by its name.
// If the language is not available, returns a dummy language
// that will always return the entry name.
//
// Language name matching is case-insensitive.
func (l *Languages) GetLanguage(lang string) *Language {
	if lang, ok := l.languages[strings.ToLower(lang)]; ok {
		return lang
	}
	return &Language{
		name:  "dummy",
		lines: make(map[string]string, 0),
		validation: validationLines{
			rules:  make(map[string]string, 0),
			fields: make(map[string]string, 0),
		},
	}
}

// GetDefault is an alias for `l.GetLanguage(l.Default)`
func (l *Languages) GetDefault() *Language {
	return l.GetLanguage(l.Default)
}

// IsAvailable returns true if the language is available.
func (l *Languages) IsAvailable(lang string) bool {
	_, exists := l.languages[strings.ToLower(lang)]
	return exists
}

// GetAvailableLanguages returns a slice of all loaded languages.
// This can be used to generate different routes for all languages
// supported by your applications.
//
// Language names are returned in lower case in a non-deterministic order.
//
//	/en/products
//	/fr/produits
//	...
func (l *Languages) GetAvailableLanguages() []string {
	return lo.Keys(l.languages)
}

// DetectLanguage detects the language to use based on the given lang string.
// The given lang string can use the HTTP "Accept-Language" header format.
//
// If "*" is provided, the default language will be used.
// If multiple languages are given, the first available language will be used,
// and if none are available, the default language will be used.
// If no variant is given (for example "en"), the first available variant will be used.
// A language given a quality value of 0 is not acceptable (RFC 9110 section 12.4.2)
// and is never used, unless it is the default language and no other language matched.
func (l *Languages) DetectLanguage(lang string) *Language {
	values := httputil.ParseMultiValuesHeader(lang)
	for _, lang := range values {
		if lang.Priority == 0 { // Not acceptable according to RFC 9110
			continue
		}
		if lang.Value == "*" { // Accept anything, so return default language
			break
		}
		if match, ok := l.languages[strings.ToLower(lang.Value)]; ok {
			return match
		}
	}

	return l.GetLanguage(l.Default)
}

// Get a language line.
//
// For validation rules messages and field names, use a dot-separated path:
//   - "validation.rules.<rule_name>"
//   - "validation.fields.<field_name>"
//
// For normal lines, just use the name of the line. Note that if you have
// a line called "validation", it won't conflict with the dot-separated paths.
//
// If not found, returns the exact "line" argument.
//
// The placeholders parameter is a variadic associative slice of placeholders and their
// replacement. In the following example, the placeholder ":username" will be replaced
// with the Name field in the user struct.
//
//	lang.Get("en-US", "greetings", ":username", user.Name)
func (l *Languages) Get(lang string, line string, placeholders ...string) string {
	language, exists := l.languages[strings.ToLower(lang)]
	if !exists {
		return line
	}

	return language.Get(line, placeholders...)
}

func readLangFile(fs fsutil.FS, path string, dest any) (err error) {
	if !fsutil.FileExists(fs, path) {
		return nil
	}

	langFile, _ := fs.Open(path)
	defer func() {
		closeErr := langFile.Close()
		if err == nil && closeErr != nil {
			err = errwrap.New(closeErr)
		}
	}()

	err = json.NewDecoder(langFile).Decode(&dest)
	if err != nil {
		err = errwrap.Errorf("failed to load language file %s: %w", path, err)
	}
	return
}

func mergeLang(dst *Language, src *Language) {
	maps.Copy(dst.lines, src.lines)
	maps.Copy(dst.validation.rules, src.validation.rules)
	maps.Copy(dst.validation.fields, src.validation.fields)
}
