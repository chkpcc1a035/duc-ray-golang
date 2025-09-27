package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"time"
)

// Configuration structure
type Config struct {
	APIToken     string `json:"api_token"`
	ZoneID       string `json:"zone_id"`
	RecordName   string `json:"record_name"`
	RecordType   string `json:"record_type"`
	TTL          int    `json:"ttl"`
	UpdateInterval int  `json:"update_interval_minutes"`
}

// Cloudflare API structures
type DNSRecord struct {
	ID      string `json:"id"`
	Type    string `json:"type"`
	Name    string `json:"name"`
	Content string `json:"content"`
	TTL     int    `json:"ttl"`
}

type CloudflareResponse struct {
	Success bool        `json:"success"`
	Errors  []string    `json:"errors"`
	Result  []DNSRecord `json:"result"`
}

type UpdateRequest struct {
	Type    string `json:"type"`
	Name    string `json:"name"`
	Content string `json:"content"`
	TTL     int    `json:"ttl"`
}

func main() {
	log.Println("Starting Cloudflare DDNS Updater...")

	// Load configuration
	config, err := loadConfig("config.json")
	if err != nil {
		log.Fatal("Error loading config:", err)
	}

	// Validate configuration
	if err := validateConfig(config); err != nil {
		log.Fatal("Invalid configuration:", err)
	}

	log.Printf("Monitoring: %s (%s record)", config.RecordName, config.RecordType)
	log.Printf("Update interval: %d minutes", config.UpdateInterval)

	// Main loop
	for {
		if err := updateDNS(config); err != nil {
			log.Printf("Error updating DNS: %v", err)
		}
		
		// Wait for next update
		time.Sleep(time.Duration(config.UpdateInterval) * time.Minute)
	}
}

func loadConfig(filename string) (*Config, error) {
	// Check if config file exists
	if _, err := os.Stat(filename); os.IsNotExist(err) {
		// Create default config file
		defaultConfig := &Config{
			APIToken:       "your_cloudflare_api_token_here",
			ZoneID:         "your_zone_id_here",
			RecordName:     "your_domain_or_subdomain_here", // or subdomain.example.com
			RecordType:     "A",
			TTL:            300,
			UpdateInterval: 5,
		}
		
		log.Printf("Config file not found. Creating default config: %s", filename)
		return defaultConfig, saveConfig(filename, defaultConfig)
	}

	file, err := os.Open(filename)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	var config Config
	decoder := json.NewDecoder(file)
	err = decoder.Decode(&config)
	return &config, err
}

func saveConfig(filename string, config *Config) error {
	file, err := os.Create(filename)
	if err != nil {
		return err
	}
	defer file.Close()

	encoder := json.NewEncoder(file)
	encoder.SetIndent("", "  ")
	return encoder.Encode(config)
}

func validateConfig(config *Config) error {
	if config.APIToken == "your_cloudflare_api_token_here" || config.APIToken == "" {
		return fmt.Errorf("please set your Cloudflare API token in config.json")
	}
	if config.ZoneID == "your_zone_id_here" || config.ZoneID == "" {
		return fmt.Errorf("please set your Cloudflare Zone ID in config.json")
	}
	if config.RecordName == "example.com" || config.RecordName == "" {
		return fmt.Errorf("please set your domain/subdomain name in config.json")
	}
	return nil
}

func getCurrentIP() (string, error) {
	resp, err := http.Get("https://api.ipify.org")
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", err
	}

	return string(body), nil
}

func getDNSRecord(config *Config) (*DNSRecord, error) {
	url := fmt.Sprintf("https://api.cloudflare.com/client/v4/zones/%s/dns_records?type=%s&name=%s", 
		config.ZoneID, config.RecordType, config.RecordName)

	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return nil, err
	}

	req.Header.Set("Authorization", "Bearer "+config.APIToken)
	req.Header.Set("Content-Type", "application/json")

	client := &http.Client{}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	var cfResp CloudflareResponse
	if err := json.NewDecoder(resp.Body).Decode(&cfResp); err != nil {
		return nil, err
	}

	if !cfResp.Success {
		return nil, fmt.Errorf("Cloudflare API error: %v", cfResp.Errors)
	}

	if len(cfResp.Result) == 0 {
		return nil, fmt.Errorf("DNS record not found: %s", config.RecordName)
	}

	return &cfResp.Result[0], nil
}

func updateDNSRecord(config *Config, recordID, newIP string) error {
	url := fmt.Sprintf("https://api.cloudflare.com/client/v4/zones/%s/dns_records/%s", 
		config.ZoneID, recordID)

	updateReq := UpdateRequest{
		Type:    config.RecordType,
		Name:    config.RecordName,
		Content: newIP,
		TTL:     config.TTL,
	}

	jsonData, err := json.Marshal(updateReq)
	if err != nil {
		return err
	}

	req, err := http.NewRequest("PUT", url, bytes.NewBuffer(jsonData))
	if err != nil {
		return err
	}

	req.Header.Set("Authorization", "Bearer "+config.APIToken)
	req.Header.Set("Content-Type", "application/json")

	client := &http.Client{}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	var cfResp CloudflareResponse
	if err := json.NewDecoder(resp.Body).Decode(&cfResp); err != nil {
		return err
	}

	if !cfResp.Success {
		return fmt.Errorf("failed to update DNS record: %v", cfResp.Errors)
	}

	return nil
}

func updateDNS(config *Config) error {
	// Get current public IP
	currentIP, err := getCurrentIP()
	if err != nil {
		return fmt.Errorf("failed to get current IP: %v", err)
	}

	// Get current DNS record
	record, err := getDNSRecord(config)
	if err != nil {
		return fmt.Errorf("failed to get DNS record: %v", err)
	}

	// Check if update is needed
	if record.Content == currentIP {
		log.Printf("IP unchanged: %s", currentIP)
		return nil
	}

	// Update DNS record
	log.Printf("IP changed: %s -> %s", record.Content, currentIP)
	if err := updateDNSRecord(config, record.ID, currentIP); err != nil {
		return fmt.Errorf("failed to update DNS record: %v", err)
	}

	log.Printf("Successfully updated %s to %s", config.RecordName, currentIP)
	return nil
}