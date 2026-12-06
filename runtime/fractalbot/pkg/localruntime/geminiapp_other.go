//go:build !darwin || !cgo

package localruntime

import "errors"

type unsupportedGeminiUIBackend struct{}

func defaultGeminiUIBackend() geminiUIBackend {
	return unsupportedGeminiUIBackend{}
}

func (unsupportedGeminiUIBackend) CheckTrusted() error {
	return errors.New("geminiApp Accessibility relay requires a macOS cgo build")
}

func (unsupportedGeminiUIBackend) FindPID(string) (int, error) {
	return 0, errors.New("geminiApp Accessibility relay requires a macOS cgo build")
}

func (unsupportedGeminiUIBackend) WindowCount(int) int { return 0 }

func (unsupportedGeminiUIBackend) Inspect(int, string) (geminiUIState, error) {
	return geminiUIState{}, errors.New("geminiApp Accessibility relay requires a macOS cgo build")
}

func (unsupportedGeminiUIBackend) PressByIdentifier(int, string) error {
	return errors.New("geminiApp Accessibility relay requires a macOS cgo build")
}

func (unsupportedGeminiUIBackend) SetComposerValue(int, string) error {
	return errors.New("geminiApp Accessibility relay requires a macOS cgo build")
}

func (unsupportedGeminiUIBackend) ComposerIsEmpty(int) (bool, error) {
	return false, errors.New("geminiApp Accessibility relay requires a macOS cgo build")
}
