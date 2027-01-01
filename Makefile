VERSION ?= 0.0.10

.PHONY: test check build-cli build-gui-windows android-ffmpeg android-aar android-apk clean

test:
	cd bilidl && go test -count=1 ./...
	cd bilidl-gui && go test -count=1 ./...

check: test
	node --check bilidl-gui/web/app.js

build-cli:
	cd bilidl && go build -trimpath -ldflags "-s -w -X main.version=$(VERSION)" -o bilidl .

build-gui-windows:
	cd bilidl-gui && $(MAKE) dist-windows VERSION=$(VERSION)

android-ffmpeg:
	bash android/scripts/build-ffmpeg-android.sh

android-aar:
	bash android/scripts/build-aar.sh

android-apk:
	cd android && gradle --no-daemon :app:assembleRelease

clean:
	rm -rf bilidl/dist bilidl/bilidl bilidl/bilidl.exe bilidl-gui/dist bilidl-gui/bilidl-gui bilidl-gui/bilidl-gui.exe