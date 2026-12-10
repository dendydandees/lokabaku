.PHONY: build test test-scale verify bench etl-demo clean

BIN_DIR := bin

build:
	@mkdir -p $(BIN_DIR)
	go build -o $(BIN_DIR)/lokabaku ./cmd/lokabaku
	go build -o $(BIN_DIR)/lokabaku-etl ./cmd/lokabaku-etl

test:
	go vet ./...
	go test -v -race -short ./...

test-scale:
	go test -v ./pkg/alamat -run TestScale83K

verify: build
	./$(BIN_DIR)/lokabaku-etl verify \
		--data pkg/alamat/data/wilayah_mvp.json \
		--golden testdata/golden_addresses.json

bench: build
	./$(BIN_DIR)/lokabaku bench -n 10000

etl-demo: build
	./$(BIN_DIR)/lokabaku-etl build \
		--version 2025.1-demo \
		--kemendagri testdata/etl/kemendagri.sql \
		--bps testdata/etl/bps_bridging.json \
		--postal testdata/etl/kodepos.sql \
		--coords testdata/etl/big_centroids.geojson \
		--aliases data/aliases_id.csv \
		--out dist

clean:
	rm -rf $(BIN_DIR) dist
