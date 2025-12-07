// chaincode.go
package main

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/hyperledger/fabric-contract-api-go/contractapi"
	"github.com/hyperledger/fabric-chaincode-go/pkg/cid"
)

// ProductContract implements the chaincode for product tracking
type ProductContract struct {
	contractapi.Contract
}

// Product model
type Product struct {
	ProductID      string         `json:"productId"`
	Code           string         `json:"code"`
	ManufactureTS  string         `json:"manufactureTs"`
	Producer       string         `json:"producer"`
	CurrentLocation string        `json:"currentLocation"`
	Route          []string       `json:"route"`
	History        []HistoryEntry `json:"history"`
	Sale           *SaleInfo      `json:"sale,omitempty"`
	Status         string         `json:"status"` // e.g., CREATED, IN_TRANSIT, IN_STOCK, SOLD, CLOSED
}

// HistoryEntry represents one step in the chain
type HistoryEntry struct {
	From      string `json:"from"`
	To        string `json:"to"`
	ActorID   string `json:"actorId"`
	Action    string `json:"action"`
	Timestamp string `json:"timestamp"`
	Note      string `json:"note,omitempty"`
	Signature string `json:"signature,omitempty"` // client-side signature (optional)
}

// SaleInfo stores sale details - careful with personal data (KVKK)
type SaleInfo struct {
	BuyerTC   string `json:"buyerTc"`
	Timestamp string `json:"timestamp"`
	ActorID   string `json:"actorId"`
	Signature string `json:"signature,omitempty"`
}

// ======= Helpers =======

func getClientID(ctx contractapi.TransactionContextInterface) (string, error) {
	// uses fabric-chaincode-go/pkg/cid to extract invoker identity
	id, err := cid.GetID(ctx.GetStub())
	if err != nil {
		return "", fmt.Errorf("failed to get client identity: %v", err)
	}
	return id, nil
}

func nowISO() string {
	return time.Now().UTC().Format(time.RFC3339)
}

// ======= Chaincode functions =======

// InitLedger optionally populates ledger with sample data
func (pc *ProductContract) InitLedger(ctx contractapi.TransactionContextInterface) error {
	// optional: add initial products if you like
	return nil
}

// CreateProduct - only factory should call this (we'll not enforce org in this minimal example)
func (pc *ProductContract) CreateProduct(ctx contractapi.TransactionContextInterface, productId string, code string, manufactureTs string, producer string, routeJson string) error {
	exists, err := ctx.GetStub().GetState(productId)
	if err != nil {
		return fmt.Errorf("failed to read state: %v", err)
	}
	if len(exists) != 0 {
		return fmt.Errorf("product %s already exists", productId)
	}

	var route []string
	if len(routeJson) > 0 {
		if err := json.Unmarshal([]byte(routeJson), &route); err != nil {
			return fmt.Errorf("invalid routeJson: %v", err)
		}
	}

	product := Product{
		ProductID:      productId,
		Code:           code,
		ManufactureTS:  manufactureTs,
		Producer:       producer,
		CurrentLocation: producer, // initially at producer
		Route:          route,
		History:        []HistoryEntry{},
		Status:         "CREATED",
	}

	actor, _ := getClientID(ctx)
	product.History = append(product.History, HistoryEntry{
		From:      "",
		To:        producer,
		ActorID:   actor,
		Action:    "CREATE",
		Timestamp: nowISO(),
		Note:      "Product created",
	})

	bytes, err := json.Marshal(product)
	if err != nil {
		return err
	}
	return ctx.GetStub().PutState(productId, bytes)
}

// TransferProduct - from current location to next location (DepoyaGonder)
func (pc *ProductContract) TransferProduct(ctx contractapi.TransactionContextInterface, productId string, to string, signature string, note string) error {
	product, err := pc.readProduct(ctx, productId)
	if err != nil {
		return err
	}

	actor, _ := getClientID(ctx)

	entry := HistoryEntry{
		From:      product.CurrentLocation,
		To:        to,
		ActorID:   actor,
		Action:    "TRANSFER",
		Timestamp: nowISO(),
		Note:      note,
		Signature: signature, // signature created by client if desired
	}

	product.History = append(product.History, entry)
	product.CurrentLocation = to
	product.Status = "IN_TRANSIT"

	return pc.putProduct(ctx, productId, product)
}

// ReceiveProduct - called by the receiving station when scanning barcode (DepoyaGeldi)
func (pc *ProductContract) ReceiveProduct(ctx contractapi.TransactionContextInterface, productId string, signature string, note string) error {
	product, err := pc.readProduct(ctx, productId)
	if err != nil {
		return err
	}

	actor, _ := getClientID(ctx)

	entry := HistoryEntry{
		From:      "", // could set previous location
		To:        product.CurrentLocation,
		ActorID:   actor,
		Action:    "RECEIVE",
		Timestamp: nowISO(),
		Note:      note,
		Signature: signature,
	}

	product.History = append(product.History, entry)
	product.Status = "IN_STOCK"

	return pc.putProduct(ctx, productId, product)
}

// SellProduct - eczacı satış yaptığında çağrılır; dikkat: TC gibi kişisel verileri hash'le ya da off-chain tut
func (pc *ProductContract) SellProduct(ctx contractapi.TransactionContextInterface, productId string, buyerTc string, signature string) error {
	product, err := pc.readProduct(ctx, productId)
	if err != nil {
		return err
	}

	actor, _ := getClientID(ctx)

	sale := &SaleInfo{
		BuyerTC:   buyerTc,
		Timestamp: nowISO(),
		ActorID:   actor,
		Signature: signature,
	}
	product.Sale = sale
	product.Status = "SOLD"
	product.History = append(product.History, HistoryEntry{
		From:      product.CurrentLocation,
		To:        "CONSUMER",
		ActorID:   actor,
		Action:    "SELL",
		Timestamp: nowISO(),
		Note:      "Product sold",
		Signature: signature,
	})

	return pc.putProduct(ctx, productId, product)
}

// QueryProduct returns full product record
func (pc *ProductContract) QueryProduct(ctx contractapi.TransactionContextInterface, productId string) (*Product, error) {
	return pc.readProduct(ctx, productId)
}

// ======= Internal helpers =======

func (pc *ProductContract) readProduct(ctx contractapi.TransactionContextInterface, productId string) (*Product, error) {
	bytes, err := ctx.GetStub().GetState(productId)
	if err != nil {
		return nil, fmt.Errorf("failed to read product: %v", err)
	}
	if len(bytes) == 0 {
		return nil, fmt.Errorf("product %s not found", productId)
	}
	var product Product
	if err := json.Unmarshal(bytes, &product); err != nil {
		return nil, fmt.Errorf("failed to unmarshal product: %v", err)
	}
	return &product, nil
}

func (pc *ProductContract) putProduct(ctx contractapi.TransactionContextInterface, productId string, product *Product) error {
	bytes, err := json.Marshal(product)
	if err != nil {
		return err
	}
	return ctx.GetStub().PutState(productId, bytes)
}

// ======= main =======

func main() {
	chaincode, err := contractapi.NewChaincode(&ProductContract{})
	if err != nil {
		fmt.Printf("Error create product chaincode: %s", err.Error())
		return
	}
	if err := chaincode.Start(); err != nil {
		fmt.Printf("Error starting product chaincode: %s", err.Error())
	}
}
