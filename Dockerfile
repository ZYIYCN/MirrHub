# syntax=docker/dockerfile:1
FROM --platform=$BUILDPLATFORM golang:1.27-bookworm AS build
ARG TARGETOS
ARG TARGETARCH
ARG R8_VERSION=9.5.34
WORKDIR /src
RUN apt-get update \
	&& apt-get install -y --no-install-recommends ca-certificates curl openjdk-17-jdk-headless \
	&& rm -rf /var/lib/apt/lists/*
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
COPY web ./web
COPY android/capture ./android/capture
RUN curl -fsSL "https://dl.google.com/dl/android/maven2/com/android/tools/r8/${R8_VERSION}/r8-${R8_VERSION}.jar" -o /tmp/r8.jar \
	&& mkdir -p /out/capture-classes /out/capture-dex \
	&& javac --release 8 -encoding UTF-8 -d /out/capture-classes android/capture/*.java \
	&& jar cf /out/easyphone-capture-classes.jar -C /out/capture-classes . \
	&& java -cp /tmp/r8.jar com.android.tools.r8.D8 --min-api 21 --output /out/capture-dex /out/easyphone-capture-classes.jar \
	&& jar cf /out/easyphone-capture.jar -C /out/capture-dex classes.dex
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w" -o /out/easyphone ./cmd/easyphone

FROM debian:trixie-slim
ENV DEBIAN_FRONTEND=noninteractive
RUN apt-get update \
    && apt-get install -y --no-install-recommends adb ca-certificates \
    && rm -rf /var/lib/apt/lists/* \
    && mkdir -p /root/.android /var/lib/easyphone
COPY --from=build /out/easyphone /usr/local/bin/easyphone
COPY --from=build /out/easyphone-capture.jar /usr/local/share/easyphone/capture.jar
ENV EASYPHONE_HTTP_ADDR=0.0.0.0:8080 \
    EASYPHONE_CAPTURE_HELPER=/usr/local/share/easyphone/capture.jar \
    EASYPHONE_SETTINGS_PATH=/var/lib/easyphone/settings.json \
    EASYPHONE_PAIRED_PATH=/var/lib/easyphone/paired.json \
    EASYPHONE_EMAIL_PATH=/var/lib/easyphone/email.json \
    EASYPHONE_ARTIFACT_PATH=/var/lib/easyphone/artifacts \
    EASYPHONE_MAX_SESSIONS=12 \
    EASYPHONE_MAX_SIZE=1920 \
    EASYPHONE_BITRATE=12000000 \
    EASYPHONE_MAX_FPS=30 \
    EASYPHONE_WEBRTC_UDP_MIN=40000 \
    EASYPHONE_WEBRTC_UDP_MAX=40127
EXPOSE 8080/tcp 40000-40127/udp
VOLUME ["/root/.android", "/var/lib/easyphone"]
ENTRYPOINT ["/usr/local/bin/easyphone"]
