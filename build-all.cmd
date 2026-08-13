@echo off
echo Building multi-platform grok2api image and pushing to Docker Hub...

:: Ensure buildx is ready
docker buildx create --use --name grok2api-builder || true
docker buildx use grok2api-builder

:: Build and push multi-arch image
docker buildx build --platform linux/amd64,linux/arm64,linux/arm/v7,linux/ppc64le,linux/s390x --push --tag chenyme/grok2api:latest --file Dockerfile . --progress=plain

echo Build and push completed. Image: chenyme/grok2api:latest
echo Platforms: linux/amd64, linux/arm64, linux/arm/v7, linux/ppc64le, linux/s390x

:: Also tag as latest and version
docker buildx build --platform linux/amd64,linux/arm64,linux/arm/v7,linux/ppc64le,linux/s390x --push --tag chenyme/grok2api:%VERSION% --file Dockerfile . --progress=plain

echo Done. Multi-platform images pushed to Docker Hub.