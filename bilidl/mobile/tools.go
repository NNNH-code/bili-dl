//go:build tools

package mobile

// Keep golang.org/x/mobile in the module graph so `gomobile bind` can load
// golang.org/x/mobile/bind when building the Android AAR.
import _ "golang.org/x/mobile/bind"
