package sync

import (
	"net/http"
	"strings"
	"testing"
	"time"
)

func awsExampleSigner() signer {
	return signer{accessKeyID: "AKIAIOSFODNN7EXAMPLE", secretAccessKey: "wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY", region: "us-east-1", service: "s3"}
}

var awsExampleTime = time.Date(2013, 5, 24, 0, 0, 0, 0, time.UTC)

func TestSigV4MatchesTheAWSDocumentedS3Examples(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name    string
		method  string
		url     string
		headers map[string]string
		body    string
		want    string
	}{
		{
			name:    "GET object with range",
			method:  http.MethodGet,
			url:     "https://examplebucket.s3.amazonaws.com/test.txt",
			headers: map[string]string{"Range": "bytes=0-9"},
			want:    "SignedHeaders=host;range;x-amz-content-sha256;x-amz-date,Signature=f0e8bdb87c964420e857bd35b5d6ed310bd44f0170aba48dd91039c6036bdb41",
		},
		{
			name:    "PUT object",
			method:  http.MethodPut,
			url:     "https://examplebucket.s3.amazonaws.com/test$file.text",
			headers: map[string]string{"Date": "Fri, 24 May 2013 00:00:00 GMT", "X-Amz-Storage-Class": "REDUCED_REDUNDANCY"},
			body:    "Welcome to Amazon S3.",
			want:    "SignedHeaders=date;host;x-amz-content-sha256;x-amz-date;x-amz-storage-class,Signature=98ad721746da40c64f1a55b78f14c238d841ea1380cd77a1b5971af0ece108bd",
		},
		{
			name:   "GET bucket lifecycle",
			method: http.MethodGet,
			url:    "https://examplebucket.s3.amazonaws.com/?lifecycle",
			want:   "SignedHeaders=host;x-amz-content-sha256;x-amz-date,Signature=fea454ca298b7da1c68078a5d1bdbfbbe0d65c699e0f91ac7a200a0136783543",
		},
		{
			name:   "GET bucket list objects",
			method: http.MethodGet,
			url:    "https://examplebucket.s3.amazonaws.com/?max-keys=2&prefix=J",
			want:   "SignedHeaders=host;x-amz-content-sha256;x-amz-date,Signature=34b48302e7b5fa45bde8084f4b7868a86f0a534bc59db6670ed5711ef69dc6f7",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req, err := http.NewRequest(tc.method, tc.url, strings.NewReader(tc.body))
			if err != nil {
				t.Fatal(err)
			}
			for k, v := range tc.headers {
				req.Header.Set(k, v)
			}
			awsExampleSigner().sign(req, hexSHA256([]byte(tc.body)), awsExampleTime)
			want := "AWS4-HMAC-SHA256 Credential=AKIAIOSFODNN7EXAMPLE/20130524/us-east-1/s3/aws4_request," + tc.want
			if got := req.Header.Get("Authorization"); got != want {
				t.Errorf("Authorization\n得到 %s\n要   %s", got, want)
			}
		})
	}
}

func TestSigV4BuildsTheDocumentedCanonicalRequestAndStringToSign(t *testing.T) {
	t.Parallel()
	req, err := http.NewRequest(http.MethodGet, "https://examplebucket.s3.amazonaws.com/test.txt", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Range", "bytes=0-9")
	emptyHash := hexSHA256(nil)
	canonical, toSign := awsExampleSigner().signSteps(req, emptyHash, awsExampleTime)
	wantCanonical := strings.Join([]string{
		"GET",
		"/test.txt",
		"",
		"host:examplebucket.s3.amazonaws.com",
		"range:bytes=0-9",
		"x-amz-content-sha256:" + emptyHash,
		"x-amz-date:20130524T000000Z",
		"",
		"host;range;x-amz-content-sha256;x-amz-date",
		emptyHash,
	}, "\n")
	if canonical != wantCanonical {
		t.Errorf("canonical request\n得到 %s\n要   %s", canonical, wantCanonical)
	}
	wantToSign := strings.Join([]string{
		"AWS4-HMAC-SHA256",
		"20130524T000000Z",
		"20130524/us-east-1/s3/aws4_request",
		"7344ae5b7ee6c3e7e6b0fe0640412a37625d1fbfff95c48bbb2dc43964946972",
	}, "\n")
	if toSign != wantToSign {
		t.Errorf("string to sign\n得到 %s\n要   %s", toSign, wantToSign)
	}
}
