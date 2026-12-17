# Changelog

## [2.0.0](https://github.com/amoniacou/external-dns-digitalocean-webhook/compare/v1.0.4...v2.0.0) (2026-12-17)


### ⚠ BREAKING CHANGES

* the default ports are swapped. To keep the old ones, set --port=8080 --health-port=8888 (or WEBHOOK_PORT=8080 and HEALTH_PORT=8888); otherwise point probes and Prometheus at port 8080 and drop a webhook-provider-url of http://localhost:8080.

### Bug Fixes

* keep the default when an integer environment variable is not a number ([9d8d07f](https://github.com/amoniacou/external-dns-digitalocean-webhook/commit/9d8d07fcb08d43105e560ffc972354e3d19cb2f9))
* **server:** wait for both servers to shut down before Start returns ([9d8d07f](https://github.com/amoniacou/external-dns-digitalocean-webhook/commit/9d8d07fcb08d43105e560ffc972354e3d19cb2f9))
* use the external-dns default ports for the webhook and health listeners ([9d8d07f](https://github.com/amoniacou/external-dns-digitalocean-webhook/commit/9d8d07fcb08d43105e560ffc972354e3d19cb2f9))

## [1.0.4](https://github.com/amoniacou/external-dns-digitalocean-webhook/compare/v1.0.3...v1.0.4) (2026-10-02)


### Bug Fixes

* **ci:** use go.mod Go version in release workflow ([bdbe409](https://github.com/amoniacou/external-dns-digitalocean-webhook/commit/bdbe4099279fc541ba2e62fe69e959fe618c83ee))

## [1.0.3](https://github.com/amoniacou/external-dns-digitalocean-webhook/compare/v1.0.2...v1.0.3) (2026-10-01)


### Bug Fixes

* adapt to external-dns v0.23 MXTarget.GetHost signature ([2989dce](https://github.com/amoniacou/external-dns-digitalocean-webhook/commit/2989dceb8f55f2f60847be2528f8bd50b7aa5f8e))

## [1.0.2](https://github.com/amoniacou/external-dns-digitalocean-webhook/compare/v1.0.1...v1.0.2) (2026-07-21)


### Bug Fixes

* Fix parsing args ([8a61ffb](https://github.com/amoniacou/external-dns-digitalocean-webhook/commit/8a61ffb2324f6f0907faa16496321e7bb8296be9))

## [1.0.1](https://github.com/amoniacou/external-dns-digitalocean-webhook/compare/v1.0.0...v1.0.1) (2026-07-21)


### Miscellaneous Chores

* release 1.0.1 ([85a1ce6](https://github.com/amoniacou/external-dns-digitalocean-webhook/commit/85a1ce67da9cbabb4900e9763bdcde1c2c31c558))

## [1.0.0](https://github.com/amoniacou/external-dns-digitalocean-webhook/compare/v0.1.3...v1.0.0) (2026-07-20)


### ⚠ BREAKING CHANGES

* Separate webhook API and public health checks/metrics. Fixes #24

### Features

* Separate webhook API and public health checks/metrics. Fixes [#24](https://github.com/amoniacou/external-dns-digitalocean-webhook/issues/24) ([b4ec22b](https://github.com/amoniacou/external-dns-digitalocean-webhook/commit/b4ec22b4f705cc88741bf9dddbe569fdf3bfd9a8))

## [0.1.3](https://github.com/amoniacou/external-dns-digitalocean-webhook/compare/v0.1.2...v0.1.3) (2026-03-23)


### Bug Fixes

* Proper checking of MX records ([1ea85fe](https://github.com/amoniacou/external-dns-digitalocean-webhook/commit/1ea85fe7db70b136ffd989d99ef62b61bc5ef83d))

## [0.1.2](https://github.com/amoniacou/external-dns-digitalocean-webhook/compare/v0.1.1...v0.1.2) (2026-02-09)


### Bug Fixes

* **docs:** Fix documentation as we are running distroless ([d4f915a](https://github.com/amoniacou/external-dns-digitalocean-webhook/commit/d4f915a51f254dfe299546e3de0a55e42194ea69))
* Fix crash on transport ([90ec513](https://github.com/amoniacou/external-dns-digitalocean-webhook/commit/90ec513102d3783c33dc92088a71352034bcee5f))
* fix release tagging ([e4ca645](https://github.com/amoniacou/external-dns-digitalocean-webhook/commit/e4ca645690fadcd1606f3e2a23b224a5280edafd))

## [0.1.1](https://github.com/amoniacou/external-dns-digitalocean-webhook/compare/v0.1.0...v0.1.1) (2026-02-01)


### Bug Fixes

* merge release and release-please ([f0b8f6a](https://github.com/amoniacou/external-dns-digitalocean-webhook/commit/f0b8f6a3167db58af0412778583a463fef3c0c6b))

## 0.1.0 (2026-02-01)


### Miscellaneous Chores

* initial release ([d19be19](https://github.com/amoniacou/external-dns-digitalocean-webhook/commit/d19be198631490280d9f2cac7a41f4273f2139a0))
