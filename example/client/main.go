package main

import (
	"bytes"
	"crypto/tls"
	"flag"
	"fmt"
	"io"
	"log"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"sync"

	quic "github.com/lucas-clemente/quic-go"

	"github.com/lucas-clemente/quic-go/h2quic"
	"github.com/lucas-clemente/quic-go/internal/utils"
)

func uploadFile(client *http.Client, url string, filename string) error {

	// 打开文件
	file, err := os.Open(filename)
	if err != nil {
		return err
	}
	defer file.Close()

	// multipart body
	body := &bytes.Buffer{}
	writer := multipart.NewWriter(body)

	part, err := writer.CreateFormFile("uploadfile", filepath.Base(filename))
	if err != nil {
		return err
	}

	// 写入文件内容
	_, err = io.Copy(part, file)
	if err != nil {
		return err
	}

	err = writer.Close()
	if err != nil {
		return err
	}

	// 构造 POST 请求
	req, err := http.NewRequest(http.MethodPost, url, body)
	if err != nil {
		return err
	}

	req.Header.Set("Content-Type", writer.FormDataContentType())

	// 发送请求
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}

	fmt.Printf("Server Response: %s\n", string(respBody))

	return nil
}

func main() {

	verbose := flag.Bool("v", false, "verbose")
	multipath := flag.Bool("m", false, "multipath")
	output := flag.String("o", "", "logging output")

	// 上传文件
	file := flag.String("f", "", "file to upload")

	flag.Parse()

	urls := flag.Args()

	if *file == "" {
		log.Fatal("please specify upload file with -f")
	}

	if *verbose {
		utils.SetLogLevel(utils.LogLevelDebug)
	} else {
		utils.SetLogLevel(utils.LogLevelInfo)
	}
	utils.SetLogTimeFormat("")

	if *output != "" {
		logfile, err := os.Create(*output)
		if err != nil {
			panic(err)
		}
		defer logfile.Close()
		log.SetOutput(logfile)
	}

	quicConfig := &quic.Config{
		CreatePaths: *multipath,
	}

	tr := &h2quic.RoundTripper{
		QuicConfig: quicConfig,
		TLSClientConfig: &tls.Config{
			InsecureSkipVerify: true,
		},
	}

	hclient := &http.Client{
		Transport: tr,
	}

	var wg sync.WaitGroup
	wg.Add(len(urls))

	for _, addr := range urls {

		utils.Infof("POST %s", addr)

		go func(addr string) {

			err := uploadFile(hclient, addr, *file)
			if err != nil {
				log.Printf("upload failed: %v", err)
			} else {
				utils.Infof("upload success")
			}

			wg.Done()

		}(addr)
	}

	wg.Wait()
}
