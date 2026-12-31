package ttf

import (
	"encoding/binary"
	"github.com/xypwn/filediver/stingray/damaged"
	"io"
)

type Header struct {
	Size uint32
	_    [12]uint8
}

type TTF struct {
	Header
	Data []byte
}

func (x TTF) MarshalBinary() ([]byte, error) {
	return x.Data, nil
}

func LoadTTF(r io.Reader) (_ *TTF, err error) {
	defer damaged.Recover(&err)
	var hdr Header
	if err := binary.Read(r, binary.LittleEndian, &hdr); err != nil {
		return nil, err
	}
	data := damaged.Make[byte](r, hdr.Size)
	if err := binary.Read(r, binary.LittleEndian, data); err != nil {
		return nil, err
	}
	return &TTF{
		Header: hdr,
		Data:   data,
	}, nil
}
