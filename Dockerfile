FROM golang:1.24 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /logos ./cmd/logos \
 && /logos validate ./curriculum

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /logos /logos
COPY --from=build /src/curriculum /curriculum
ENV LOGOS_CURRICULUM_DIR=/curriculum
EXPOSE 8080
ENTRYPOINT ["/logos", "serve"]
